// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture/cite"
)

// TestRefs finds events by the start of their refs.
//
//	tests: Store.Refs
//	behaviour: finds events by the start of their refs
//	ft:id=karl.store.find.refs
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestRefs(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 100, sess("a"), lines("x", 100)...)
	stored := all(t, s)
	ref := stored[41].Ref
	for _, length := range []int{8, 9, 32} {
		got, err := s.Refs(t.Context(), ref[:length], 5)
		if err != nil {
			t.Fatal(err)
		}
		keys(t, got, "x:42")
	}
	var want []string
	for _, e := range stored {
		if e.Ref[:1] == ref[:1] {
			want = append(want, e.Ref)
		}
	}
	slices.Sort(want)
	got, err := s.Refs(t.Context(), ref[:1], 3)
	if err != nil || len(got) != min(3, len(want)) || got[0].Ref != want[0] {
		t.Errorf("one digit gave %v, %v", got, err)
	}
}

// TestRefsRefusesWhatIsNotOne takes only the start of a ref.
//
//	tests: Store.Refs
//	behaviour: refuses what is not the start of a ref
//	anti-test of: TestRefs
//	ft:id=karl.store.find.refs_refuses_what_is_not_one
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestRefsRefusesWhatIsNotOne(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	long := fmt.Sprintf("%033d", 0)
	for _, prefix := range []string{"", "AB", "xy", "a b", long} {
		if _, err := s.Refs(t.Context(), prefix, 5); err == nil {
			t.Errorf("%q was taken", prefix)
		}
	}
}

// long is a made up id of the shape a harness writes, which a cite cuts to
// its first eight characters.
func long(n int) string {
	return fmt.Sprintf("0a1b2c3d-0000-4000-8000-%012d", n)
}

// withID is a session whose platform id is the one given.
func withID(key, id string) stream.Session {
	s := sess(key)
	s.About.SetId(id)
	return s
}

// citedAs stores sessions that cites could confuse.
func citedAs(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t))
	put(t, s, 3, withID("a", long(1)), lines("a", 3)...)
	put(t, s, 3, withID("b", long(2)), lines("b", 3)...)
	put(t, s, 0, withID("fork", long(3)), item("a:2", 2))
	put(t, s, 3, withID("sub", "agent-7f"), lines("s", 3)...)
	put(t, s, 3, withID("near", long(1)+"$$x"), lines("n", 3)...)
	return s
}

// TestCited gives every event on a cited line, in every session the cite
// can mean.
//
//	tests: Store.Cited
//	behaviour: gives every event a cite can mean, and no other
//	ft:id=karl.store.find.cited
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestCited(t *testing.T) {
	t.Parallel()
	s := citedAs(t)
	cases := map[string][]string{
		"0a1b2c3d:2":      {"a:2", "b:2"},
		"agent-7f:3":      {"s:3"},
		long(1) + "$$x:1": {"n:1"},
		"0a1b2c3d:9":      nil,
		"ffffffff:1":      nil,
		"agent-7:3":       nil,
	}
	for text, want := range cases {
		ref, err := cite.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Cited(t.Context(), ref)
		if errors.Is(err, ErrNotFound) != (want == nil) {
			t.Errorf("%s gave %v", text, err)
		}
		keys(t, got, want...)
	}
}
