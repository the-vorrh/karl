package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash"
	"io"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
	"github.com/the-vorrh/karl/store"
)

// Source is what a backup is made of, which *store.Store has.
type Source interface {
	Dump(ctx context.Context, visit func(store.Row) error) error
}

const (
	// window is how far back compression looks, which is what bounds the
	// memory of it at both ends.
	window = 1 << 20
	// pacedEvery is how many lines are one unit of work.
	pacedEvery = 500
	// kept is the longest line whose room is kept for the next.
	kept = 1 << 20
)

// writing is a backup being written.
type writing struct {
	to     io.Writer
	sum    hash.Hash
	buf    bytes.Buffer
	counts Counts
	lines  int
	paced  func()
}

// unsealed is the output of a backup that is not encrypted, which leaves
// what it writes to open.
type unsealed struct{ io.Writer }

// Close does nothing: the writer is its owner's to close.
func (unsealed) Close() error { return nil }

// Write writes what src holds to out, and calls paced now and then. With
// keys it is read by the holder of any of their private halves; with none
// it is not encrypted.
func Write(
	ctx context.Context, out io.Writer, src Source, keys []age.Recipient,
	paced func(),
) (Counts, error) {
	sealed := io.WriteCloser(unsealed{out})
	if len(keys) > 0 {
		var err error
		if sealed, err = age.Encrypt(out, keys...); err != nil {
			return Counts{}, fmt.Errorf("backup: %w", err)
		}
	}
	packed, err := zstd.NewWriter(sealed, zstd.WithEncoderCRC(true),
		zstd.WithWindowSize(window), zstd.WithEncoderConcurrency(1))
	if err != nil {
		return Counts{}, fmt.Errorf("backup: %w", err)
	}
	w := &writing{to: packed, sum: sha256.New(), paced: paced}
	err = w.line(line{Version: version})
	if err == nil {
		err = src.Dump(ctx, w.row)
	}
	if err == nil {
		err = w.end()
	}
	// Both are closed whatever happened, to let go of what they hold.
	err = errors.Join(err, packed.Close(), sealed.Close())
	if err != nil {
		return Counts{}, fmt.Errorf("backup: %w", err)
	}
	return w.counts, nil
}

// line writes one line.
func (w *writing) line(l line) error {
	if w.buf.Cap() > kept {
		w.buf = bytes.Buffer{}
	}
	w.buf.Reset()
	if err := json.MarshalWrite(&w.buf, &l); err != nil {
		return err
	}
	w.buf.WriteByte('\n')
	_, err := w.Write(w.buf.Bytes())
	w.wrote()
	return err
}

// Write takes part of a line into the file and the hash.
func (w *writing) Write(p []byte) (int, error) {
	w.sum.Write(p)
	return w.to.Write(p)
}

// wrote counts a line written.
func (w *writing) wrote() {
	if w.lines++; w.paced != nil && w.lines%pacedEvery == 0 {
		w.paced()
	}
}

// long writes the line of a long event, its data in pieces rather than as
// one more copy of the whole. The members are those line would have
// written, with data last.
func (w *writing) long(l line) error {
	data := l.Event.Data
	l.Event.Data = nil
	head, err := json.Marshal(&l)
	if err != nil {
		return err
	}
	// The two braces that end it wait for the data.
	_, err = w.Write(head[:len(head)-2])
	if err == nil {
		_, err = io.WriteString(w, `,"data":"`)
	}
	if err != nil {
		return err
	}
	pieces := base64.NewEncoder(base64.StdEncoding, w)
	_, err = pieces.Write(data)
	if err = errors.Join(err, pieces.Close()); err != nil {
		return err
	}
	_, err = io.WriteString(w, "\"}}\n")
	w.wrote()
	return err
}

// end writes the last line, which is not part of its own hash.
func (w *writing) end() error {
	last := endLine{Counts: w.counts,
		SHA256: hex.EncodeToString(w.sum.Sum(nil))}
	return w.line(line{End: &last})
}

// row writes one row and counts it.
func (w *writing) row(of store.Row) error {
	switch r := of.(type) {
	case *store.SessionRow:
		w.counts.Sessions++
		return w.line(line{Session: &sessionLine{r.ID, r.Key,
			r.Platform, r.Native, r.Parent, r.About, r.AboutTitle,
			r.Called, r.TitleNow, micros(r.First), micros(r.Last)}})
	case *store.EventRow:
		l := line{Event: w.event(r)}
		if len(l.Event.Data) > large {
			return w.long(l)
		}
		return w.line(l)
	case *store.NameRow:
		w.counts.Names++
		return w.line(line{Name: &nameLine{r.Session, r.Event,
			r.Position, r.Kind, r.Text}})
	case *store.MarkRow:
		w.counts.Marks++
		return w.line(line{Mark: &markLine{r.Source, r.Mark}})
	}
	return fmt.Errorf("a row of a kind not known: %T", of)
}

// event counts an event and makes its line.
func (w *writing) event(r *store.EventRow) *eventLine {
	w.counts.Events++
	w.counts.Places += len(r.Places)
	if r.Lost {
		w.counts.Lost++
	}
	l := &eventLine{ID: r.ID, Ref: hex.EncodeToString(r.Ref),
		At: micros(r.At), Kind: r.Kind, Role: r.Role, Medium: r.Medium,
		Lost:   r.Lost,
		Places: make([][3]int64, len(r.Places))}
	if !r.Lost {
		if body, ok := readable(r.Data); ok {
			l.Body = body
		} else {
			l.Data = r.Data
		}
	}
	for i, p := range r.Places {
		l.Places[i] = [3]int64{p.Session, p.Position, p.Line}
	}
	if r.Starts != nil {
		l.Block = &blockLine{r.Starts.Session, r.Starts.Results}
	}
	return l
}
