package backup

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash"
	"io"
	"iter"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
	"github.com/the-vorrh/karl/store"
)

// ErrNotWhole says that a file is not a whole backup as it was written.
var ErrNotWhole = errors.New("backup: cut short or altered")

// reading is a backup being read.
type reading struct {
	from   *bufio.Reader
	sum    hash.Hash
	counts Counts
	lines  int
	paced  func()
}

// Rows are what a backup holds, a row at a time, read with any of the
// private keys when it is encrypted. counts has what the last line says
// once that holds. A file that does not hold ends in an error, so nothing
// it gave should be kept until it has ended.
func Rows(
	in io.Reader, keys []age.Identity, counts *Counts, paced func(),
) iter.Seq2[store.Row, error] {
	return func(yield func(store.Row, error) bool) {
		if err := read(in, keys, counts, paced, yield); err != nil {
			yield(nil, err)
		}
	}
}

// Check reads a backup whole, and says what is in it.
func Check(
	in io.Reader, keys []age.Identity, paced func(),
) (Counts, error) {
	var counts Counts
	for _, err := range Rows(in, keys, &counts, paced) {
		if err != nil {
			return Counts{}, err
		}
	}
	return counts, nil
}

// read reads a backup, giving each row to yield until it wants no more.
func read(
	in io.Reader, keys []age.Identity, counts *Counts, paced func(),
	yield func(store.Row, error) bool,
) error {
	opened, err := unlock(in, keys)
	if err != nil {
		return err
	}
	unpacked, err := zstd.NewReader(opened, zstd.WithDecoderConcurrency(1),
		zstd.WithDecoderLowmem(true),
		zstd.WithDecoderMaxWindow(8*window))
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer unpacked.Close()
	r := &reading{from: bufio.NewReader(unpacked), sum: sha256.New(),
		paced: paced}
	if err := r.begin(); err != nil {
		return err
	}
	for {
		l, raw, err := r.next()
		if err != nil {
			return err
		}
		if l.End != nil {
			*counts = r.counts
			return r.ended(l.End)
		}
		r.sum.Write(raw)
		row, err := r.row(l)
		if err != nil || !yield(row, nil) {
			return err
		}
	}
}

// unlock is the compressed lines of a backup, decrypted if they need it.
func unlock(in io.Reader, keys []age.Identity) (io.Reader, error) {
	from := bufio.NewReader(in)
	head, _ := from.Peek(len(sealedBegins))
	if string(head) != sealedBegins {
		return from, nil
	}
	if len(keys) == 0 {
		return nil, errors.New("backup: it is encrypted, " +
			"and no private key was given")
	}
	opened, err := age.Decrypt(from, keys...)
	var other *age.NoIdentityMatchError
	switch {
	case errors.As(err, &other):
		return nil, errors.New("backup: not opened by this key: " +
			"it was written to another")
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrNotWhole, err)
	}
	return opened, nil
}

// next reads a line. A file that stops before its last line is not whole.
func (r *reading) next() (line, []byte, error) {
	var l line
	raw, err := r.from.ReadBytes('\n')
	if err != nil {
		return l, nil, fmt.Errorf("%w: at line %d: %w", ErrNotWhole,
			r.lines+1, err)
	}
	if r.lines++; r.paced != nil && r.lines%pacedEvery == 0 {
		r.paced()
	}
	err = json.Unmarshal(raw, &l, json.RejectUnknownMembers(true))
	if err != nil {
		return l, nil, fmt.Errorf("%w: line %d is not one of a "+
			"backup: %w", ErrNotWhole, r.lines, err)
	}
	return l, raw, nil
}

// begin reads the first line, which says the version.
func (r *reading) begin() error {
	l, raw, err := r.next()
	switch {
	case err != nil:
		return err
	case l.Version != version:
		return fmt.Errorf("backup: of version %d, and this reads %d",
			l.Version, version)
	}
	r.sum.Write(raw)
	return nil
}

// ended holds the last line to what was read, and to being the last.
func (r *reading) ended(said *endLine) error {
	if said.Counts != r.counts {
		return fmt.Errorf("%w: it says %+v and has %+v", ErrNotWhole,
			said.Counts, r.counts)
	}
	if said.SHA256 != hex.EncodeToString(r.sum.Sum(nil)) {
		return fmt.Errorf("%w: its hash is not its lines'", ErrNotWhole)
	}
	// Reading to the end has age and zstd check what they sealed.
	switch _, err := r.from.ReadByte(); {
	case err == nil:
		return fmt.Errorf("%w: something follows the last line",
			ErrNotWhole)
	case err != io.EOF:
		return fmt.Errorf("%w: %w", ErrNotWhole, err)
	}
	return nil
}

// row makes a line a row again, and counts it.
func (r *reading) row(l line) (store.Row, error) {
	switch {
	case l.Session != nil:
		r.counts.Sessions++
		s := l.Session
		return &store.SessionRow{ID: s.ID, Key: s.Key,
			Platform: s.Platform, Native: s.Native,
			Parent: s.Parent, About: s.About,
			AboutTitle: s.AboutTitle, Called: s.Called,
			TitleNow: s.Title, First: moment(s.First),
			Last: moment(s.Last)}, nil
	case l.Event != nil:
		return r.event(l.Event)
	case l.Name != nil:
		r.counts.Names++
		n := l.Name
		return &store.NameRow{Session: n.Session, Event: n.Event,
			Position: n.Position, Kind: n.Kind, Text: n.Text}, nil
	case l.Mark != nil:
		r.counts.Marks++
		return &store.MarkRow{Source: l.Mark.Source,
			Mark: l.Mark.Mark}, nil
	}
	return nil, fmt.Errorf("%w: line %d says nothing", ErrNotWhole, r.lines)
}

// event makes an event's line its row.
func (r *reading) event(l *eventLine) (store.Row, error) {
	ref, err := hex.DecodeString(l.Ref)
	if err != nil {
		return nil, fmt.Errorf("%w: line %d: %w", ErrNotWhole, r.lines,
			err)
	}
	r.counts.Events++
	r.counts.Places += len(l.Places)
	if l.Lost {
		r.counts.Lost++
	}
	data := l.Data
	if l.Body != nil {
		if data, err = stored(l.Body); err != nil {
			return nil, fmt.Errorf("backup: line %d: an "+
				"event this karl cannot read, which a "+
				"later one may: %w", r.lines, err)
		}
	}
	row := &store.EventRow{ID: l.ID, Ref: ref, At: moment(l.At),
		Kind: l.Kind, Role: l.Role, Medium: l.Medium, Data: data,
		Lost: l.Lost}
	for _, p := range l.Places {
		row.Places = append(row.Places, store.PlaceRow{
			Session: p[0], Position: p[1], Line: p[2]})
	}
	if l.Block != nil {
		row.Starts = &store.BlockRow{Session: l.Block.Session,
			Results: l.Block.Results}
	}
	return row, nil
}
