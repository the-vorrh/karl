// Package journal is what karl writes down of its own doings: each question,
// who asked it and the answer they were given, and what the service said of
// itself, as troubles that come and go.
//
// It is a file for each day in a folder, a line of JSON for each thing. It is
// not in karl's database, so that it can be written, and read, when the
// database is what is wrong. Nothing is ever taken out of it.
package journal

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// Folder is the journal's, within karl's own.
	Folder = "journal"
	// day names a file, and suffix ends its name.
	day    = "2006-01-02"
	suffix = ".jsonl"
	// Asked is the message of a question.
	Asked = "asked"
)

// The names of what a line about a question holds.
const (
	Harness = "harness"
	Session = "session"
	From    = "home"
	Request = "request"
	Answer  = "answer"
	Reason  = "reason"
	Took    = "ms"
)

// Book is a journal being written. It is for many at once.
type Book struct {
	dir string
	now func() time.Time
	// mu guards the file, and the day it is of.
	mu   sync.Mutex
	file *os.File
	of   string
}

// Open is the journal in karl's folder dir, by the clock given. No file is
// made until something is written.
func Open(dir string, now func() time.Time) *Book {
	return &Book{dir: filepath.Join(dir, Folder), now: now}
}

// Handler writes what is logged to the journal, a line each.
func (b *Book) Handler() slog.Handler {
	return slog.NewJSONHandler(b, nil)
}

// Write adds a line to today's file, in one write, so that lines are never
// mixed.
func (b *Book) Write(line []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.turn(b.now().Format(day)); err != nil {
		return 0, err
	}
	return b.file.Write(line)
}

// turn opens the file of a day, when it is not the one open.
func (b *Book) turn(today string) error {
	if b.file != nil && b.of == today {
		return nil
	}
	if err := os.MkdirAll(b.dir, 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(b.dir, today+suffix),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if b.file != nil {
		_ = b.file.Close()
	}
	b.file, b.of = file, today
	return nil
}

// Close lets the file go. A later write opens it again.
func (b *Book) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.file == nil {
		return nil
	}
	err := b.file.Close()
	b.file = nil
	return err
}

// A Book is what a handler writes to, and closes.
var _ io.WriteCloser = (*Book)(nil)
