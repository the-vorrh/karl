// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/archive"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// TestMain runs the tests beside a Postgres of their own.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.collect.pg.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestMain(m *testing.M) {
	var stop func()
	go func() {
		stop = pgtest.Start()
		close(serving)
	}()
	code := m.Run()
	<-serving
	if spoken.store != nil {
		spoken.store.Close()
	}
	stop()
	os.Exit(code)
}

// serving is closed once Postgres has started, which goes on beside the
// tests that have no use for it.
var serving = make(chan struct{})

// database opens a new empty store.
func database(t *testing.T) *store.Store {
	t.Helper()
	s := opened(t)
	t.Cleanup(s.Close)
	return s
}

// opened is a new empty store that whoever asks for must close.
func opened(t *testing.T) *store.Store {
	t.Helper()
	<-serving
	s, err := store.Open(context.Background(), pgtest.Fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// write puts a made up conversation of these messages into a file.
func write(t *testing.T, dir, id string, words ...string) {
	t.Helper()
	text := "<!-- window 1 (2020-01-02T03:04:05Z -- " +
		"2020-01-02T03:05:00Z): ChatGPT conversation " + id +
		", the branch ChatGPT showed. -->\n\n# A made-up title\n\n"
	for _, w := range words {
		text += "### 2020-01-02T03:04:05  OPERATOR\n\n" + w + "\n\n"
	}
	path := filepath.Join(dir, "01-window.md")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// stored reads back every turn's words, and the name of its holder.
func stored(t *testing.T, s *store.Store) (said []string, name string) {
	t.Helper()
	got, err := s.After(context.Background(), 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		if e.Event.HasTurn() {
			said = append(said, words(e.Event))
			name = e.Held[0].Name
		}
	}
	slices.Sort(said)
	return said, name
}

// TestArchive follows a conversation through a first run, an idle one, a
// change that drops a turn, and a new name for the agent.
//
//	tests: archive.Read, Run
//	behaviour: follows a conversation through change and renaming
//	ft:id=karl.collect.pg.archive
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestWholeUnreadable
//	added: 2026-12-22
func TestArchive(t *testing.T) {
	t.Parallel()
	s, dir := database(t), t.TempDir()
	write(t, dir, "conv-a", "one", "two", "three")
	first := ran(t, s, [4]int{1, 0, 1, 0}, sources(t, dir, "old")...)
	idle := ran(t, s, [4]int{1, 1, 0, 0}, sources(t, dir, "old")...)
	if first.Replaced != 3 || idle.Replaced != 0 || idle.Added != 0 {
		t.Fatalf("got %+v then %+v", first, idle)
	}
	write(t, dir, "conv-a", "one", "three, changed")
	ran(t, s, [4]int{1, 0, 1, 0}, sources(t, dir, "old")...)
	words, name := stored(t, s)
	if !slices.Equal(words, []string{"one", "three, changed"}) ||
		name != "old" {
		t.Fatalf("got %q called %q", words, name)
	}
	ran(t, s, [4]int{1, 0, 1, 0}, sources(t, dir, "new")...)
	if _, name := stored(t, s); name != "new" {
		t.Fatalf("called %q", name)
	}
}

// sources reads the made up archive.
func sources(t *testing.T, dir, name string) (got []stream.Source) {
	t.Helper()
	for s, err := range archive.Read(dir, name) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	return got
}

// TestInterruptedStore cancels a long session part way into a real store,
// and lets the next run finish it.
//
//	tests: Run, store.Put
//	behaviour: finishes a cancelled load into the store on the next run
//	ft:id=karl.collect.pg.interrupted_store
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestCancelledBefore
//	added: 2026-12-22
func TestInterruptedStore(t *testing.T) {
	t.Parallel()
	s := database(t)
	ctx, cancel := context.WithCancel(context.Background())
	_, err := Run(ctx, s, each(cancelling(cancel, past, more)))
	if said, _ := stored(t, s); !errors.Is(err, context.Canceled) ||
		len(said) != maxItems {
		t.Fatalf("stored %d, error %v", len(said), err)
	}
	whole := source("big", "1", false, numbered(more)...)
	r := ran(t, s, [4]int{1, 0, 1, 0}, whole)
	if said, _ := stored(t, s); r.Added != more-maxItems || len(said) != more ||

		!strings.HasPrefix(said[0], "words ") {
		t.Fatalf("added %d, stored %d", r.Added, len(said))
	}
}
