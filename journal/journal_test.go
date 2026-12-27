// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package journal_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/journal"
)

// base is a made up time, a minute before midnight.
var base = time.Date(2001, 2, 3, 23, 59, 0, 0, time.UTC)

// all keeps every entry.
func all(journal.Entry) bool { return true }

// TestWhatIsWrittenIsRead logs two questions and a trouble, over a midnight.
//
//	tests: Open, Book.Write, Book.Close, Read, Entry.By
//	behaviour: each day has its file, and all of it is read back in order
//	ft:id=karl.journal.round
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestWhatCannotBeRead
//	added: 2026-12-24
func TestWhatIsWrittenIsRead(t *testing.T) {
	t.Parallel()
	dir, now := t.TempDir(), base
	book := journal.Open(dir, func() time.Time { return now })
	log := slog.New(book.Handler())
	log.Info(journal.Asked, journal.Session, "abcdef",
		journal.From, "/homes/ada", journal.Harness, "made-up",
		journal.Request, json.RawMessage(`{"find":"otter"}`),
		journal.Answer, "one\ntwo", journal.Took, 1.5)
	now = now.Add(2 * time.Minute)
	log.Warn("the disk is nearly full", "error", "made up")
	log.Info(journal.Asked, journal.Reason, "no")
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{"2001-02-03", "2001-02-04"} {
		path := filepath.Join(dir, journal.Folder, day+".jsonl")
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
	got, err := journal.Read(dir, time.Time{}, 9, all)
	if err != nil || len(got) != 3 {
		t.Fatalf("read %+v %v", got, err)
	}
	first := got[0]
	if !first.Question() || first.Answer != "one\ntwo" ||
		string(first.Request) != `{"find":"otter"}` || first.Took != 1.5 ||
		!first.By("ada") || !first.By("abc") || !first.By("made-up") ||
		first.By("bo") || first.By("") || len(first.Rest) != 0 {
		t.Errorf("the question is %+v", first)
	}
	if got[1].Question() || got[1].Rest["error"] != "made up" {
		t.Errorf("the trouble is %+v", got[1])
	}
	if got[2].Reason != "no" {
		t.Errorf("the refusal is %+v", got[2])
	}
}

// TestWhatCannotBeRead has no journal, a line cut short, and a folder that
// is a file.
//
//	tests: Read, Book.Write
//	behaviour: no journal is nothing, a broken line is said, and what cannot be written fails
//	anti-test of: TestWhatIsWrittenIsRead
//	ft:id=karl.journal.broken
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-24
func TestWhatCannotBeRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	got, err := journal.Read(dir, base, 9, all)
	if err != nil || len(got) != 0 {
		t.Errorf("no journal gave %+v %v", got, err)
	}
	at := filepath.Join(dir, journal.Folder)
	if err := os.Mkdir(at, 0o700); err != nil {
		t.Fatal(err)
	}
	const text = `{"time":"2001-02-01T00:00:00Z","msg":"old"}` + "\n" +
		`{"time":"2001-02-03T00:00:00Z","msg":"kept"}` + "\n{\"tim"
	err = os.WriteFile(filepath.Join(at, "2001-02-03.jsonl"),
		[]byte(text), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	got, err = journal.Read(dir, base.Add(-24*time.Hour), 9, all)
	if err != nil || len(got) != 2 || got[0].Message != "kept" ||
		got[1].Level != "ERROR" {
		t.Errorf("read %+v %v", got, err)
	}
	blocked := journal.Open(filepath.Join(at, "2001-02-03.jsonl"), time.Now)
	if _, err := blocked.Write([]byte("x\n")); err == nil {
		t.Error("wrote into a folder that is a file")
	}
}

// TestManyWriteAtOnce logs from many places at once.
//
//	tests: Book.Write, Read
//	behaviour: no line is lost or mixed, and the last are given
//	ft:id=karl.journal.many
//	ft:role=concurrency
//	ft:inputs=inline
//	ft:constraints=temp-files
//	ft:objective=none
//	ft:no-antitest=TestWhatCannotBeRead
//	added: 2026-12-24
func TestManyWriteAtOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	log := slog.New(journal.Open(dir, time.Now).Handler())
	var each sync.WaitGroup
	for i := range 50 {
		each.Go(func() { log.Info(fmt.Sprint("line ", i)) })
	}
	each.Wait()
	seen := map[string]bool{}
	got, err := journal.Read(dir, time.Time{}, 50, all)
	for _, e := range got {
		seen[e.Message] = e.Level == "INFO"
	}
	if err != nil || len(seen) != 50 {
		t.Errorf("%d lines, %v", len(seen), err)
	}
	last, _ := journal.Read(dir, time.Time{}, 3, all)
	if len(last) != 3 || last[2].Message != got[49].Message {
		t.Errorf("the last are %+v", last)
	}
}
