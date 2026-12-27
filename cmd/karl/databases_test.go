// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/the-vorrh/karl/serve"
	reading "github.com/the-vorrh/karl/sessions"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/crush"
	"github.com/the-vorrh/vulture/generate/database"
	"github.com/the-vorrh/vulture/opencode"
)

// unreadable is the database left with a log and no shared memory. Vulture
// reads a log only through that file, so it cannot be read.
const unreadable = 2

// spoken is what each made database holds.
var spoken = database.Scenario{Steps: []database.Step{{Typed: true},
	{Reply: &database.Reply{Calls: []database.Call{{Tool: "bash"}}}},
	{Typed: true}}}

// atHome is one database a config names.
type atHome struct {
	harness, path string
}

// crushAt makes a crush database where a project keeps one.
func crushAt(t *testing.T, seed uint64, leftLog bool) atHome {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".crush")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	made, err := database.Crush(dir, spoken,
		database.Odd{Seed: seed, LeftLog: leftLog})
	if err != nil {
		t.Fatal(err)
	}
	return atHome{"crush", made.Path}
}

// copied is the database again under another path, its files copied.
func copied(t *testing.T, of atHome) atHome {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".crush")
	body, err := os.ReadFile(of.path)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "crush.db")
	put(t, path, string(body))
	return atHome{of.harness, path}
}

// linked is the database again under another name, a symlink.
func linked(t *testing.T, of atHome) atHome {
	t.Helper()
	path := filepath.Join(t.TempDir(), "crush.db")
	if err := os.Symlink(of.path, path); err != nil {
		t.Fatal(err)
	}
	return atHome{of.harness, path}
}

// every makes sixteen databases: fifteen of crush, two left with a log
// and the second of them without its shared memory, and one of opencode.
func every(t *testing.T) []atHome {
	t.Helper()
	var made []atHome
	for seed := range uint64(15) {
		made = append(made, crushAt(t, seed+1, seed == 1 || seed == 2))
	}
	if err := os.Remove(made[unreadable].path + "-shm"); err != nil {
		t.Fatal(err)
	}
	open, err := database.Opencode(t.TempDir(), spoken,
		database.Odd{Seed: 100})
	if err != nil {
		t.Fatal(err)
	}
	return append(made, atHome{"opencode", open.Path})
}

// writer adds messages to a crush database, as a session at work does.
type writer struct {
	db      *sql.DB
	session string
	added   atomic.Int64
	stop    chan struct{}
	done    chan error
}

// writing starts a writer on the database, its log never folded back.
func writing(t *testing.T, path string) *writer {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+
		"?_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)"+
		"&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := &writer{db: db, stop: make(chan struct{}), done: make(chan error)}
	const one = `SELECT id FROM sessions LIMIT 1`
	if err := db.QueryRowContext(t.Context(), one).Scan(
		&w.session); err != nil {
		t.Fatal(err)
	}
	go w.run()
	return w
}

// run adds a message every few milliseconds until told to stop.
func (w *writer) run() {
	for {
		select {
		case <-w.stop:
			w.done <- nil
			return
		case <-time.After(10 * time.Millisecond):
		}
		if err := w.add(context.Background()); err != nil {
			w.done <- err
			return
		}
	}
}

// add writes one made-up message.
func (w *writer) add(ctx context.Context) error {
	const insert = `INSERT INTO messages (id, session_id, role, parts,
		created_at, updated_at, finished_at) VALUES (?, ?, 'user',
		'[{"type":"text","data":{"text":"made-up late words"}},
		{"type":"finish","data":{"reason":"stop","time":1790000100}}]',
		1790000100, 1790000100, 1790000100)`
	n := w.added.Add(1)
	_, err := w.db.ExecContext(ctx, insert,
		fmt.Sprintf("made-up-late-%d", n), w.session)
	return err
}

// halt stops the writer, which must not have failed.
func (w *writer) halt(t *testing.T) {
	t.Helper()
	close(w.stop)
	if err := <-w.done; err != nil {
		t.Errorf("the writer was stopped by %v", err)
	}
}

// looks sums up every file beside each database.
func looks(t *testing.T, all []atHome) string {
	t.Helper()
	var made strings.Builder
	for _, of := range all {
		dir := filepath.Dir(of.path)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&made, "%s %x\n", path, sha256.Sum256(body))
		}
	}
	return made.String()
}

// held is what reading the databases themselves gives: the keys of the
// events, and how many sessions they are.
func held(t *testing.T, all []atHome) (keys map[string]bool, count int) {
	t.Helper()
	keys, seen := map[string]bool{}, map[string]bool{}
	homes := map[string]func(string) vulture.Home{
		"crush": crush.At, "opencode": opencode.At}
	for _, of := range all {
		library, err := vulture.OpenHomes(homes[of.harness](of.path))
		if err != nil {
			t.Fatal(err)
		}
		session := reading.Source(library, only(t, library), nil)
		seen[session.Session.Key] = true
		for item, err := range session.Items {
			if err != nil {
				t.Fatal(err)
			}
			keys[item.Key] = true
		}
	}
	return keys, len(seen)
}

// TestE2EManyDatabasesAreOnlyRead runs the built binary over sixteen
// databases, two of them also named by another path, one being written
// to and one that cannot be read, which is said.
//
//	tests: main, run, readSettings, serve.Home
//	behaviour: reads many databases without writing and stores each once
//	ft:id=karl.cmd.e2e.many_databases
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=env-gated;postgres;temp-files;env;child-process
//	ft:objective=none
//	ft:no-antitest=each database left alone is beside the one written
//	added: 2026-12-23
func TestE2EManyDatabasesAreOnlyRead(t *testing.T) {
	run, _ := fresh(t)
	<-serving
	all := every(t)
	named := append(all[:len(all):len(all)], copied(t, all[3]),
		linked(t, all[4]))
	dir, url := homedAt(t, named)
	busy, others := all[0], all[1:]
	before := looks(t, others)
	w := writing(t, busy.path)
	stop := started(t, run)
	client := serve.NewClient(dir)
	await(t, "karl to read them all while one grows", func() bool {
		status, err := client.Status(t.Context())
		return err == nil && status.Read >= len(named)-1 &&
			w.added.Load() > 5
	})
	w.halt(t)
	// The log as the writer left it, which reading must not change.
	written := looks(t, []atHome{busy})
	came, err := client.Update(t.Context())
	if err != nil || len(came.Failed) != 1 || len(came.Trouble) != 0 ||
		came.Failed[0].Origin != all[unreadable].path {
		t.Errorf("after the writing: %+v, %v", came, err)
	}
	stop()
	if now := looks(t, []atHome{busy}); now != written {
		t.Errorf("the written database changed:\n%s\nwas\n%s", now, written)
	}
	if now := looks(t, others); now != before {
		t.Errorf("a database changed:\n%s\nwas\n%s", now, before)
	}
	sameAsRead(t, url, slices.Concat(all[:unreadable], all[unreadable+1:]))
}

// homedAt writes a config naming the databases, and returns karl's folder
// and database.
func homedAt(t *testing.T, all []atHome) (dir, url string) {
	t.Helper()
	dir, url = scratch(t)
	at := filepath.Join(os.Getenv("HOME"), ".config", "karl", "config")
	text, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(text), "\n") {
		if !strings.HasPrefix(line, "home ") &&
			!strings.HasPrefix(line, "archive ") {
			lines = append(lines, line)
		}
	}
	for _, of := range all {
		lines = append(lines, "home "+of.harness+" "+of.path)
	}
	put(t, at, strings.Join(lines, "\n")+"\n")
	return dir, url
}

// sameAsRead checks that the store holds each event and session of the
// databases once.
func sameAsRead(t *testing.T, url string, all []atHome) {
	t.Helper()
	keys, count := held(t, all)
	db, err := store.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := db.Span(t.Context(), stream.Span{Subs: true}, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	standing, err := db.Standing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(keys) || len(standing) != count || count != len(all) {
		t.Errorf("%d events of %d, %d sessions of %d", len(got),
			len(keys), len(standing), count)
	}
}

// only is the one session a made database holds.
func only(t *testing.T, library *vulture.Library) *vulturev1.Session {
	t.Helper()
	var all []*vulturev1.Session
	for answer, err := range library.Sessions().List(t.Context(),
		&vulturev1.ListRequest{}) {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, answer.GetSession())
	}
	if len(all) != 1 {
		t.Fatalf("%d sessions in one made database", len(all))
	}
	return all[0]
}
