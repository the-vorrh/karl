// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// meanwhile is an index whose reads of who holds what have things written
// between them, when armed.
type meanwhile struct {
	*karl
	// standing comes before how sessions stand is read, and held after
	// what they hold has been. Each runs once. skip is how many reads of
	// how they stand to let by first.
	standing, held func()
	skip           int
}

// armed runs what a hook has been armed with, and disarms it.
func armed(f *func()) func() {
	return func() {
		if do := *f; do != nil {
			*f = nil
			do()
		}
	}
}

// interleaved is two sessions, followed by an index with those hooks.
func interleaved(t *testing.T) *meanwhile {
	m := &meanwhile{karl: real(t)}
	before := armed(&m.standing)
	h := hooks{held: armed(&m.held), standing: func() error {
		if m.skip--; m.skip < 0 {
			before()
		}
		return nil
	}}
	m.recall = opened(t, h.over(t, m.store), m.path)
	m.put(t, session("a", ""), line("a1", 100, turn("otter one")))
	m.put(t, session("b", ""), line("b1", 200, turn("otter two")))
	return m
}

// write stores items with no follow after.
func (m *meanwhile) write(
	t *testing.T, to stream.Session, items ...stream.Item,
) {
	t.Helper()
	_, err := m.store.Put(context.Background(), to, items)
	if err != nil {
		t.Fatal(err)
	}
}

// heldBy is what a search finds in one session.
func (m *meanwhile) heldBy(t *testing.T, key string, words ...string) {
	t.Helper()
	span := stream.Span{Who: []stream.Who{{Session: key}}}
	m.finds(t, "otter", span, words...)
}

// TestWrittenBetweenTheReads has a session written after what it holds was
// read and before the follow ends. The mark kept is the older one, so the
// next follow reads the session again.
//
//	tests: Recall.sync
//	behaviour: what is written between the reads is read by the next
//	ft:id=karl.recall.sync.between_reads
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestWrittenBetweenTheReads(t *testing.T) {
	t.Parallel()
	m := interleaved(t)
	m.write(t, session("a", ""), line("a2", 300, turn("otter three")))
	m.held = func() {
		m.write(t, session("a", ""), line("b1", 200, turn("otter two")))
	}
	follow(t, m.recall)
	if m.held != nil {
		t.Fatal("nothing was written between the reads")
	}
	m.heldBy(t, "a", "otter one", "otter three")
	follow(t, m.recall)
	m.heldBy(t, "a", "otter one", "otter three", "otter two")
}

// TestStoredBetweenTheReads has an event stored after the events were read
// and before how sessions stand is. Its holder is read now and the event at
// the next follow, which must still know who holds it.
//
//	tests: Recall.sync, state.seated, state.note
//	behaviour: a holder read before its event is kept for it
//	ft:id=karl.recall.sync.stored_between
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestStoredBetweenTheReads(t *testing.T) {
	t.Parallel()
	m := interleaved(t)
	// The first reads of how they stand are to know the store by, before
	// the events are read.
	m.skip, m.standing = 2, func() {
		m.write(t, session("a", ""), line("a2", 300, turn("otter three")))
	}
	follow(t, m.recall)
	m.heldBy(t, "a", "otter one")
	follow(t, m.recall)
	m.heldBy(t, "a", "otter one", "otter three")
}

// named2 is two sessions, the first called ada.
func named2(t *testing.T) *karl {
	k := real(t)
	k.put(t, session("a", ""), line("a1", 100, turn("otter one")),
		named("ada"))
	k.put(t, session("b", ""), line("b1", 200, turn("otter two")))
	return k
}

// again follows, and checks that everyone and ada hold what they should.
func again(t *testing.T, k *karl) {
	t.Helper()
	follow(t, k.recall)
	k.finds(t, "otter", stream.Span{}, "otter one", "otter two")
	ada := stream.Span{Who: []stream.Who{{Name: "ada"}}}
	k.finds(t, "otter", ada, "otter one")
}

// TestRenumbered gives the sessions other numbers, as a store made again
// might, and marks every row written, as a restore does.
//
//	tests: roster.stale, roster.written, Recall.start
//	behaviour: all of it is read again, and nothing is answered wrongly
//	ft:id=karl.recall.sync.renumbered
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAnotherStore
//	added: 2026-12-23
func TestRenumbered(t *testing.T) {
	t.Parallel()
	k := named2(t)
	was := k.recall.current()
	// A restore writes every row anew.
	pgtest.Execute(t, k.url, "UPDATE sessions SET called = called")
	again(t, k)
	if k.recall.current() != was {
		t.Error("built again for new marks alone")
	}
	// The two sessions trade keys, and so their numbers.
	for _, swap := range []string{
		"UPDATE sessions SET key = 'x' WHERE key = 'a'",
		"UPDATE sessions SET key = 'a' WHERE key = 'b'",
		"UPDATE sessions SET key = 'b' WHERE key = 'x'",
	} {
		pgtest.Execute(t, k.url, swap)
	}
	again(t, k)
	if k.recall.current() == was {
		t.Error("not built again for new numbers")
	}
	span := stream.Span{Who: []stream.Who{{Session: "b"}}}
	k.finds(t, "otter", span, "otter one")
}

// another is a store of the generation given, with sessions a and b as the
// first has them, holding only these words between them.
func another(t *testing.T, generation int64, words []string) *store.Store {
	t.Helper()
	url := pgtest.Fresh(t)
	s, err := store.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	for i, key := range []string{"a", "b"} {
		var items []stream.Item
		for j := i; j < len(words); j += 2 {
			items = append(items,
				line(words[j], 100*(j+1), turn(words[j])))
		}
		_, err := s.Put(context.Background(), session(key, ""), items)
		if err != nil {
			t.Fatal(err)
		}
	}
	pgtest.Execute(t, url,
		"UPDATE generation SET n = "+fmt.Sprint(generation))
	return s
}

// TestAnotherStore opens an index on a store that is not the one it was
// made from, though it has the same generation, as an older copy would.
//
//	tests: Recall.sound, Recall.start
//	behaviour: the index is built again from the store it has
//	ft:id=karl.recall.sync.another_store
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAnotherStore(t *testing.T) {
	t.Parallel()
	k := named2(t)
	generation, err := k.store.Generation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, words := range map[string][]string{
		"other events": {"otter seven", "otter eight", "otter nine"},
		"fewer":        {"otter four"},
	} {
		s := another(t, generation, words)
		// A copy of the first index, as if made from this store.
		path := filepath.Join(t.TempDir(), "index")
		if err := os.CopyFS(path, os.DirFS(k.path)); err != nil {
			t.Fatal(err)
		}
		r := opened(t, s, path)
		follow(t, r)
		if got := texts(find(t, r, "otter", 9)); len(got) != len(words) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// TestSyncFails has each read of who holds what fail, the first of how they
// stand, the second, the holdings, and those during a long build.
//
//	tests: Recall.sound, Recall.sync, Recall.checkpoint
//	behaviour: a follow that cannot read who holds what fails
//	ft:id=karl.recall.sync.fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestSyncFails(t *testing.T) {
	t.Parallel()
	k := named2(t)
	n := 0
	for name, c := range map[string]struct {
		standings, holdings int
		every               int
	}{
		"knowing the store": {standings: 1, every: flushBytes},
		"standing":          {standings: 2, every: flushBytes},
		"at the end":        {standings: 3, every: flushBytes},
		"holdings":          {holdings: 1, every: flushBytes},
		"part way":          {holdings: 1, every: 1},
	} {
		// Each follows the store from what the first index saved, with
		// one event more to read.
		n++
		var standings, holdings int
		failing := func(n *int, at int) func() error {
			return func() error {
				if *n++; *n == at {
					return errDown
				}
				return nil
			}
		}
		h := hooks{standing: failing(&standings, c.standings),
			holdings: failing(&holdings, c.holdings)}
		r := opened(t, h.over(t, k.store), k.path)
		r.flushBytes = c.every
		more := fmt.Sprintf("more %d", n)
		_, err := k.store.Put(context.Background(), session("c", ""),
			[]stream.Item{line(more, 400+n, turn(more))})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
