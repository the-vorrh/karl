// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// contents writes out what a store has: each event and its holders, the
// names, and the counts.
func contents(t *testing.T, s *Store) string {
	var b strings.Builder
	for _, e := range all(t, s) {
		fmt.Fprintf(&b, "%s %v %q", keyOf(e), e.Time,
			e.Event.GetTurn().GetTexts())
		for _, h := range e.Held {
			fmt.Fprintf(&b, " %s=%s/%s@%d:%d", h.Session.Key, h.Name,
				h.Title, h.Position, h.Line)
		}
		b.WriteByte('\n')
	}
	names, err := s.Names(t.Context())
	if err != nil {
		t.Error(err)
	}
	fmt.Fprintln(&b, names, strings.Join(rowsOf(t, s, kept), "\n"))
	return b.String()
}

// giving gives items one at a time, having first called before with the place
// of each, and ends in an error if there is one.
func giving(
	items []stream.Item, before func(int), err error,
) func(func(stream.Item, error) bool) {
	return func(yield func(stream.Item, error) bool) {
		for i, it := range items {
			before(i)
			if !yield(it, nil) {
				return
			}
		}
		if err != nil {
			yield(stream.Item{}, err)
		}
	}
}

// before is a store whose session a holds two events, one of them held by b
// too.
func before(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t))
	put(t, s, 2, sess("a"), item("old", 1), item("shared", 2))
	put(t, s, 0, sess("b"), item("shared", 1))
	return s
}

// repeating are items whose keys come again, changed, further on.
func repeating() []stream.Item {
	other := said("other words", vulturev1.Role_ROLE_ASSISTANT, 9)
	// The same event as is stored, at another place in the session.
	shared := item("shared", 2)
	shared.Position = 4
	return []stream.Item{item("x", 1), item("y", 2),
		named("n", 3, "bo"), eventAt("x", 9, other), named("n", 10, "cy"),
		shared, item("z", 5), item("x", 1), item("y", 8),
		eventAt("shared", 11, other)}
}

// TestRepeatsInLaterBatches replaces with a source whose keys repeat, all in
// one batch and then one item to a batch. All in one, the first of each key
// is kept by a set of those seen.
//
//	tests: Store.ReplaceFrom
//	behaviour: keeps the first of a key, however far on it comes again
//	ft:id=karl.store.batch.repeats
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestRepeatsInLaterBatches(t *testing.T) {
	t.Parallel()
	var got []string
	for _, bytes := range []int{batchBytes, 700, 1} {
		s := before(t)
		s.batch = bytes
		was := generation(t, s)
		replace(t, s, sess("a"), repeating()...)
		agreed(t, s)
		got = append(got, contents(t, s))
		if generation(t, s) != was+1 {
			t.Errorf("batches of %d: generation not raised once", bytes)
		}
	}
	for _, want := range []string{`x `, `["words of x"] a=bo/@1:1`,
		`["words of shared"] a=bo/@4:2 b=/@1:1`} {
		if !strings.Contains(got[0], want) {
			t.Errorf("lacks %s in\n%s", want, got[0])
		}
	}
	if got[1] != got[0] || got[2] != got[0] {
		t.Errorf("batches differ:\n%s\n%s\n%s", got[0], got[1], got[2])
	}
}

// errRead is a made failure of reading.
var errRead = errors.New("made up failure")

// TestAReplaceShowsOnlyAtTheEnd looks at the store part way through a
// replace, and then fails the reading near the end of another.
//
//	tests: Store.ReplaceFrom
//	behaviour: shows nothing until done, and nothing at all if reading fails
//	ft:id=karl.store.batch.atomic
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestAReplaceShowsOnlyAtTheEnd(t *testing.T) {
	t.Parallel()
	for _, fails := range []error{nil, errRead} {
		s := before(t)
		s.batch = 1
		old, was, during := contents(t, s), generation(t, s), ""
		look := func(i int) {
			if i == 4 {
				during = contents(t, s) + fmt.Sprint(generation(t, s))
			}
		}
		items := append(lines("new", 3), changedItem("old", 4),
			item("last", 5))
		_, err := s.ReplaceFrom(t.Context(), sess("a"),
			giving(items, look, fails))
		if !errors.Is(err, fails) || during != old+fmt.Sprint(was) {
			t.Fatalf("%v: seen part way:\n%s", err, during)
		}
		now, n := contents(t, s), generation(t, s)
		if fails != nil && (now != old || n != was) ||
			fails == nil && (now == old || n != was+1) {
			t.Errorf("%v: generation %d from %d:\n%s", fails, n, was, now)
		}
		agreed(t, s)
	}
}

// changedItem is an item of a key with other words than item gives it.
func changedItem(key string, position int) stream.Item {
	user := vulturev1.Role_ROLE_USER
	return eventAt(key, position, said("changed", user, position))
}

// TestAReadThatFailsAtOnce begins nothing for a source that gives only an
// error.
//
//	tests: Store.ReplaceFrom
//	behaviour: changes nothing when the first read fails
//	anti-test of: TestAReplaceShowsOnlyAtTheEnd
//	ft:id=karl.store.batch.fails_at_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestAReadThatFailsAtOnce(t *testing.T) {
	t.Parallel()
	s := before(t)
	old := contents(t, s)
	_, err := s.ReplaceFrom(t.Context(), sess("a"), giving(nil, nil, errRead))
	if !errors.Is(err, errRead) || contents(t, s) != old {
		t.Errorf("got %v", err)
	}
}

// sizes are the batches of items, as their first place and how many, with
// the error that ended them.
func sizes(items []stream.Item, limit, count int, err error) string {
	var got []string
	for b, failed := range batches(
		giving(items, func(int) {}, err), limit, count) {
		if failed != nil {
			return strings.Join(append(got, failed.Error()), " ")
		}
		got = append(got, fmt.Sprintf("%d+%d", b.first, len(b.items)))
	}
	return strings.Join(got, " ")
}

// TestBatchesAreBounded cuts items by bytes and by number, a large one
// alone.
//
//	tests: batches
//	behaviour: bounds a batch by bytes and count, a large item alone
//	ft:id=karl.store.batch.bounds
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestBatchesAreBounded(t *testing.T) {
	t.Parallel()
	small := lines("s", 5)
	big := wordy("big", 3, 5000)
	mixed := slices.Concat(small[:2], []stream.Item{big}, small[2:])
	for name, c := range map[string]struct{ got, want string }{
		"by count": {sizes(small, 1<<20, 2, nil), "0+2 2+2 4+1"},
		"large":    {sizes(mixed, 2000, 9, nil), "0+2 2+1 3+3"},
		"all big":  {sizes(small[:2], 1, 9, nil), "0+1 1+1"},
		"failed": {sizes(small[:3], 1<<20, 2, errRead),
			"0+2 made up failure"},
		"none": {sizes(nil, 1, 1, nil), ""},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", name, c.got, c.want)
		}
	}
	// With no more wanted, no more is read, however the batch filled.
	for name, limit := range map[string][2]int{
		"by size": {1, 9}, "by count": {1 << 20, 2},
	} {
		read := 0
		from := giving(small, func(int) { read++ }, nil)
		for range batches(from, limit[0], limit[1]) {
			break
		}
		if read > 3 {
			t.Errorf("%s: read %d items", name, read)
		}
	}
}

// TestAfterIsBoundedByBytes reads large events with a follower's bound, and
// still reaches the last of them.
//
//	tests: Store.After
//	behaviour: gives fewer large events than asked, never none while more
//	ft:id=karl.store.batch.after
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestAfterIsBoundedByBytes(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 3, sess("a"), wordy("w1", 1, 3000), wordy("w2", 2, 3000),
		wordy("w3", 3, 3000))
	for bytes, want := range map[int]string{
		1 << 20: "[3]", 7000: "[2 1]", 1: "[1 1 1]",
	} {
		s.after = bytes
		var got []int
		for at := int64(0); ; {
			some, err := s.After(t.Context(), at, 99)
			if err != nil {
				t.Fatal(err)
			}
			if len(some) == 0 {
				break
			}
			got, at = append(got, len(some)), some[len(some)-1].ID
		}
		if fmt.Sprint(got) != want {
			t.Errorf("%d bytes: answers of %v", bytes, got)
		}
	}
}

// TestARefusedReplaceStopsReading replaces a session that cannot be kept,
// one item to a batch, so that items are still waiting when it is refused.
//
//	tests: Store.Replace
//	behaviour: refuses a session it cannot keep and stores nothing of it
//	ft:id=karl.store.batch.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestARefusedReplaceStopsReading(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	s.batch = 1
	err := s.Replace(t.Context(), stream.Session{}, lines("x", 3))
	if err == nil || len(all(t, s)) != 0 {
		t.Errorf("got %v", err)
	}
}
