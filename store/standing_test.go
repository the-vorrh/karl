// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// stood is each session by its key, as it stands.
func stood(t *testing.T, s *Store) map[string]Standing {
	t.Helper()
	got, err := s.Standing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]Standing{}
	for _, st := range got {
		all[st.Key] = st
	}
	return all
}

// heldBy says what each of some sessions holds, by their keys, as a line of
// the events' own keys in the order stored.
func heldBy(t *testing.T, s *Store, keys ...string) string {
	t.Helper()
	all := stood(t, s)
	var sids []int64
	for _, key := range keys {
		sids = append(sids, all[key].ID)
	}
	held, err := s.Holdings(t.Context(), sids)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for i, key := range keys {
		got, err := s.Get(t.Context(), held[sids[i]])
		if err != nil {
			t.Fatal(err)
		}
		var events []string
		for _, e := range got {
			k, _ := registry.Load(e.Ref)
			events = append(events, fmt.Sprint(k))
		}
		out += fmt.Sprintf("%s=%v ", key, events)
	}
	return out
}

// pairs is two sessions, one named and with two events, one with one.
func pairs(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t))
	put(t, s, 3, sess("a"), item(keyed("x"), 1), item(keyed("y"), 2),
		named(keyed("n"), 3, "ada"))
	put(t, s, 1, sess("b"), item(keyed("z"), 1))
	return s
}

// TestStanding reads how sessions stand and what they hold.
//
//	tests: Store.Standing, Store.Holdings
//	behaviour: each session's row, and the ids of what it holds
//	ft:id=karl.store.standing.standing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-by=TestMarkStays
//	added: 2026-12-23
func TestStanding(t *testing.T) {
	t.Parallel()
	s := pairs(t)
	put(t, s, 1, sub("s", "id-a"), item(keyed("w"), 1))
	all := stood(t, s)
	a, sub := all["a"], all["s"]
	if len(all) != 3 || a.Called != "ada" || a.Platform != "claude" ||
		a.Native != "id-a" || a.Parent != "" || sub.Parent != "id-a" {
		t.Errorf("%+v", all)
	}
	got := heldBy(t, s, "a", "b", "s")
	if got != "a=[x y n] b=[z] s=[w] " {
		t.Error(got)
	}
	none, err := s.Holdings(t.Context(), []int64{-1})
	if err != nil || len(none) != 0 {
		t.Error(none, err)
	}
}

// changed lists the sessions whose marks differ from those given.
func changed(was, now map[string]Standing) []string {
	var keys []string
	for key, st := range now {
		if st.Mark != was[key].Mark {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// unmoving are the changes no new event and no new generation tell of, and
// the sessions each must mark.
var unmoving = []struct {
	name  string
	write func(context.Context, *Store) error
	marks []string
	after string
}{
	{"a fork of stored events", func(ctx context.Context, s *Store) error {
		_, err := s.Put(ctx, sess("f"), []stream.Item{item("x", 1)})
		return err
	}, []string{"f"}, "a=[x y n] f=[x] "},
	{"stored events come to a session", func(
		ctx context.Context, s *Store) error {
		_, err := s.Put(ctx, sess("a"), []stream.Item{item("z", 9)})
		return err
	}, []string{"a"}, "a=[x y n z] "},
	{"a parent learned late", func(ctx context.Context, s *Store) error {
		_, err := s.Put(ctx, sub("a", "id-b"), nil)
		return err
	}, []string{"a"}, "a=[x y n] "},
	{"a shared event dropped", func(ctx context.Context, s *Store) error {
		_, err := s.Put(ctx, sess("b"), []stream.Item{item("x", 2)})
		if err != nil {
			return err
		}
		return s.Replace(ctx, sess("b"), []stream.Item{item("z", 1)})
	}, []string{"b"}, "a=[x y n] b=[z] "},
}

// TestMarkMoves makes each change that nothing else would tell of. The
// session's mark must move, or a reader would never look again.
//
//	tests: Store.Standing, enterSession
//	behaviour: every write of a session changes its mark
//	ft:id=karl.store.standing.mark_moves
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestMarkMoves(t *testing.T) {
	t.Parallel()
	for _, c := range unmoving {
		s := pairs(t)
		was := stood(t, s)
		generation, err := s.Generation(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err := c.write(t.Context(), s); err != nil {
			t.Fatal(c.name, err)
		}
		now, err := s.Generation(t.Context())
		after, err2 := s.After(t.Context(), 0, 99)
		if err != nil || err2 != nil || now != generation || len(after) != 4 {
			t.Errorf("%s: something else told of it", c.name)
		}
		if got := changed(was, stood(t, s)); !slices.Equal(got, c.marks) {
			t.Errorf("%s marked %v, want %v", c.name, got, c.marks)
		}
		keys := []string{"a"}
		if c.marks[0] != "a" {
			keys = append(keys, c.marks[0])
		}
		if got := heldBy(t, s, keys...); got != c.after {
			t.Errorf("%s: %s", c.name, got)
		}
	}
}

// TestMarkStays leaves sessions alone, and one written beside them: their
// marks stay, so a reader reads none of them again.
//
//	tests: Store.Standing
//	behaviour: a session not written keeps its mark
//	anti-test of: TestMarkMoves
//	ft:id=karl.store.standing.mark_stays
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestMarkStays(t *testing.T) {
	t.Parallel()
	s := pairs(t)
	was := stood(t, s)
	if !maps.Equal(was, stood(t, s)) {
		t.Error("changed by being read")
	}
	put(t, s, 1, sess("b"), item("more", 2))
	if got := changed(was, stood(t, s)); !slices.Equal(got, []string{"b"}) {
		t.Errorf("marked %v", got)
	}
}
