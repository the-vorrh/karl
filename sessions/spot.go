package sessions

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/stream"
)

// errStale says a transcript is not what was read before, so that nothing
// remembered of it holds.
var errStale = errors.New("sessions: the transcript is not as it was")

// spot is where one line lies. Sum is its hash, for a line the state
// remembers itself and no index names.
type spot struct {
	Line, Offset, Length int64
	Sum                  []byte
}

// piece is one line handed to vulture again: a stored one, or a made one.
type piece struct {
	at   spot
	made string
}

// reader reads the piece from its file.
func (of piece) reader(file io.ReaderAt) io.Reader {
	if of.made != "" {
		return strings.NewReader(of.made)
	}
	return io.NewSectionReader(file, of.at.Offset, of.at.Length)
}

// lineAt reads the line at a spot, which must still be a whole line.
func lineAt(file io.ReaderAt, at spot) ([]byte, error) {
	before := min(at.Offset, 1)
	read := make([]byte, before+at.Length)
	_, err := file.ReadAt(read, at.Offset-before)
	switch {
	case errors.Is(err, io.EOF):
		return nil, errStale
	case err != nil:
		return nil, err
	}
	body := read[before:]
	whole := bytes.HasSuffix(body, []byte("\n"))
	if before == 1 && read[0] != '\n' || !whole {
		return nil, errStale
	}
	return body, nil
}

// summed is a spot with the hash of its line.
func summed(file io.ReaderAt, at spot) (spot, error) {
	hash := sha256.New()
	_, err := io.Copy(hash, io.NewSectionReader(file, at.Offset, at.Length))
	at.Sum = hash.Sum(nil)
	return at, err
}

// finder reads back the lines of the part already read.
type finder struct {
	// file is the transcript, and index where its lines are.
	file  io.ReaderAt
	index stream.Index
	// upto is the last line that part holds. The index may know of later
	// ones, from a read that did not finish.
	upto int64
	// refs are what a line is indexed under.
	refs func(line []byte) []int64
}

// marked chooses a line the state remembers, once its hash shows it is
// still there.
func (f *finder) marked(at *spot, chosen map[int64]spot) error {
	now, err := summed(f.file, *at)
	if err != nil || !bytes.Equal(now.Sum, at.Sum) {
		return errors.Join(err, errStale)
	}
	chosen[at.Line] = *at
	return nil
}

// find chooses the lines indexed under any of the refs, each checked to
// still be the one indexed, and hands each to also.
func (f *finder) find(ctx context.Context, refs map[int64]bool,
	chosen map[int64]spot, also func([]byte)) error {
	if len(refs) == 0 {
		return nil
	}
	rows, err := f.index.Find(ctx, slices.Sorted(maps.Keys(refs)))
	if err != nil {
		return err
	}
	slices.SortFunc(rows, byLine)
	for _, row := range rows {
		if row.Number > f.upto {
			continue
		}
		if err := f.check(row, chosen, also); err != nil {
			return err
		}
	}
	return nil
}

// byLine orders index rows by line.
func byLine(a, b stream.Line) int { return int(a.Number - b.Number) }

// check reads one indexed line back and chooses it.
func (f *finder) check(row stream.Line, chosen map[int64]spot,
	also func([]byte)) error {
	at := spot{Line: row.Number, Offset: row.Offset, Length: row.Length}
	body, err := lineAt(f.file, at)
	if err != nil {
		return err
	}
	if !slices.Contains(f.refs(body), row.Ref) {
		return errStale
	}
	chosen[at.Line] = at
	if also != nil {
		also(body)
	}
	return nil
}
