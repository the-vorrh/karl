package lines

// Reading a file's lines, one at a time, each as long as it is.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// reader is one file part way through.
type reader struct {
	path string
	in   *bufio.Reader
	// line is the number of the last line read.
	line int
	// blank counts the lines passed over for being empty.
	blank int
}

// loose lets the rest of a line be as its writer left it: what is read from
// it is checked as protojson is read, which refuses text that is not UTF-8.
var loose = json.JoinOptions(jsontext.AllowInvalidUTF8(true),
	jsontext.AllowDuplicateNames(true))

// written is the part of a line that is read.
type written struct {
	Session jsontext.Value `json:"session"`
	Event   jsontext.Value `json:"event"`
}

// fail names the file and line, and never quotes what is there.
func (r *reader) fail(why string) error {
	return fmt.Errorf("lines: %s:%d: %s", r.path, r.line, why)
}

// next is the next line that is not blank, or io.EOF.
func (r *reader) next() (written, error) {
	for {
		text, err := r.in.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return written{}, fmt.Errorf("lines: %w", err)
		}
		if len(text) == 0 {
			return written{}, io.EOF
		}
		r.line++
		if len(bytes.TrimSpace(text)) == 0 {
			r.blank++
			continue
		}
		var w written
		if json.Unmarshal(text, &w, loose) != nil {
			return written{}, r.fail("not a JSON object")
		}
		return w, nil
	}
}

// session reads the first line.
func (r *reader) session() (*vulturev1.Session, error) {
	w, err := r.next()
	if errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("lines: %s: nothing in it", r.path)
	}
	if err != nil {
		return nil, err
	}
	about := &vulturev1.Session{}
	if w.Session == nil || protojson.Unmarshal(w.Session, about) != nil {
		return nil, r.fail("not a session")
	}
	if about.GetId() == "" {
		return nil, r.fail("a session with no id")
	}
	return about, nil
}

// event reads the next line, or gives io.EOF.
func (r *reader) event() (*vulturev1.Event, error) {
	w, err := r.next()
	if err != nil {
		return nil, err
	}
	of := &vulturev1.Event{}
	if w.Event == nil || protojson.Unmarshal(w.Event, of) != nil {
		return nil, r.fail("not an event")
	}
	if !of.HasOf() {
		return nil, r.fail("an event of no kind")
	}
	return of, nil
}

// items gives the file's events, or the error that stopped it.
func (f file) items(account *stream.Account,
	yield func(stream.Item, error) bool) {
	harness := f.about.GetFormat().GetHarnessVersion()
	*account = stream.Account{Version: stream.TypeName(harness)}
	if err := f.read(account, yield); err != nil {
		yield(stream.Item{}, err)
	}
}

// read yields every event, and fails if the file is not as it was listed.
func (f file) read(account *stream.Account,
	yield func(stream.Item, error) bool) error {
	from, err := os.Open(f.path)
	if err != nil {
		return fmt.Errorf("lines: %w", err)
	}
	defer from.Close()
	sum, count := sha256.New(), &counter{}
	r := &reader{path: f.path, in: bufio.NewReader(
		io.TeeReader(from, io.MultiWriter(sum, count)))}
	if _, err := r.session(); err != nil {
		return err
	}
	k := newKeyer(f)
	for {
		of, err := r.event()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		account.Count(fate(of), "")
		if !yield(k.item(of), nil) {
			return nil
		}
	}
	if !bytes.Equal(sum.Sum(nil), f.sum[:]) {
		const changed = "lines: %s: changed while it was read"
		return fmt.Errorf(changed, f.path)
	}
	// The session's line and the blank ones give no event.
	account.Count(stream.UnitKept, "")
	for range r.blank {
		account.Count(stream.UnitBlank, "")
	}
	account.Units = count.all()
	return nil
}
