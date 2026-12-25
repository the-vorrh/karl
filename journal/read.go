package journal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Entry is one line of the journal.
type Entry struct {
	At      time.Time       `json:"time"`
	Level   string          `json:"level"`
	Message string          `json:"msg"`
	Harness string          `json:"harness"`
	Session string          `json:"session"`
	Home    string          `json:"home"`
	Request json.RawMessage `json:"request"`
	Answer  string          `json:"answer"`
	Reason  string          `json:"reason"`
	Took    float64         `json:"ms"`
	// Rest is whatever else it holds, by name.
	Rest map[string]any `json:"-"`
}

// Question says that an entry is one, and not the service's own words.
func (e Entry) Question() bool { return e.Message == Asked }

// By says that a question came from a session whose id begins so, from a
// home of that name, or from a harness called that.
func (e Entry) By(who string) bool {
	return who != "" && (strings.HasPrefix(e.Session, who) ||
		filepath.Base(e.Home) == who || e.Home == who ||
		e.Harness == who)
}

// fields are the names an Entry has a place for.
var fields = []string{"time", "level", "msg", Harness, Session, From,
	Request, Answer, Reason, Took}

// read makes an entry of a line. One that cannot be read says so.
func read(line []byte) Entry {
	var e Entry
	err := json.Unmarshal(line, &e)
	if err == nil {
		err = json.Unmarshal(line, &e.Rest)
	}
	if err != nil {
		return Entry{Level: "ERROR",
			Message: "a line that cannot be read: " + err.Error()}
	}
	maps.DeleteFunc(e.Rest, func(name string, _ any) bool {
		return slices.Contains(fields, name)
	})
	return e
}

// Read gives the last of what the journal in karl's folder dir has since a
// time, up to limit of those keep takes, oldest first. karl need not be
// running. A folder with no journal has nothing in it.
func Read(
	dir string, since time.Time, limit int, keep func(Entry) bool,
) ([]Entry, error) {
	all, err := os.ReadDir(filepath.Join(dir, Folder))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var last []Entry
	for _, file := range all {
		of, is := strings.CutSuffix(file.Name(), suffix)
		// A day may have been named in another zone.
		if !is || of < since.AddDate(0, 0, -1).Format(day) {
			continue
		}
		path := filepath.Join(dir, Folder, file.Name())
		err := each(path, func(e Entry) {
			old := !e.At.IsZero() && e.At.Before(since)
			if old || !keep(e) {
				return
			}
			last = append(last, e)
			last = last[max(0, len(last)-limit):]
		})
		if err != nil {
			return nil, err
		}
	}
	return last, nil
}

// each reads a file's lines.
func each(path string, do func(Entry)) error {
	file, err := os.Open(path) // #nosec G304 -- karl's own folder
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	lines := bufio.NewReader(file)
	for {
		line, err := lines.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			do(read(line))
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
