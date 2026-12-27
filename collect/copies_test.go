// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"slices"
	"testing"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// copyAt is a copy of session a, kept at an origin.
func copyAt(origin, stamp string, whole bool, events ...string) stream.Source {
	s := source("a", stamp, whole, events...)
	s.Origin = origin
	return s
}

// TestMarkPerOrigin checks that two copies keep marks of their own, so that
// neither is read again, and that no key and origin pass for another pair.
//
//	tests: Run, markName
//	behaviour: keeps a mark for each copy of a session
//	ft:id=karl.collect.copies.mark_per_origin
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestMarkPerOrigin(t *testing.T) {
	t.Parallel()
	s := database(t)
	live := copyAt("live", "1", false, "x")
	old := copyAt("old", "2", false, "x", "y")
	ran(t, s, [4]int{2, 0, 2, 0}, live, old)
	ran(t, s, [4]int{2, 2, 0, 0}, live, old)
	one, two := source("a:b", "1", false), source("a", "1", false)
	one.Origin, two.Origin = "c", ":bc"
	if markName(one) == markName(two) {
		t.Fatal(markName(one))
	}
}

// holds compares what the store holds of the session.
func holds(t *testing.T, s *store.Store, want ...string) {
	t.Helper()
	if got := held(t, s, "a"); !slices.Equal(got, want) {
		t.Fatalf("held %q, want %q", got, want)
	}
}

// TestOneWholeCopy checks that a whole session kept in one place is still
// replaced, so that what it removes goes.
//
//	tests: Run
//	behaviour: replaces a whole session kept in one place
//	anti-test of: TestTwoWholeCopies
//	ft:id=karl.collect.copies.one_whole_copy
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestOneWholeCopy(t *testing.T) {
	t.Parallel()
	s := database(t)
	ran(t, s, [4]int{1, 0, 1, 0}, copyAt("here", "1", true, "x", "y"))
	r := ran(t, s, [4]int{1, 0, 1, 0}, copyAt("here", "2", true, "y"))
	holds(t, s, "y")
	if r.Replaced != 1 {
		t.Fatalf("got %+v", r)
	}
}

// TestTwoWholeCopies changes two copies by turns. Neither may drop what the
// other holds, whichever is stored first and however often they change.
//
//	tests: Run
//	behaviour: never lets one copy of a session drop what another holds
//	ft:id=karl.collect.copies.two_whole_copies
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestTwoWholeCopies(t *testing.T) {
	t.Parallel()
	s := database(t)
	before := generation(t, s)
	ran(t, s, [4]int{1, 0, 1, 0}, copyAt("here", "1", true, "x", "h"))
	ran(t, s, [4]int{1, 0, 1, 0}, copyAt("there", "1", true, "x", "t"))
	holds(t, s, "h", "t", "x")
	ran(t, s, [4]int{1, 0, 1, 0}, copyAt("here", "2", true, "x", "h2"))
	holds(t, s, "h", "h2", "t", "x")
	r := ran(t, s, [4]int{1, 0, 1, 0},
		copyAt("there", "2", true, "x", "t2"))
	holds(t, s, "h", "h2", "t", "t2", "x")
	if r.Replaced != 0 || r.Added != 1 || generation(t, s) != before {
		t.Fatalf("got %+v, or something was removed", r)
	}
	ran(t, s, [4]int{2, 2, 0, 0}, copyAt("here", "2", true, "x"),
		copyAt("there", "2", true, "x"))
}

// TestWholeCopyUnreadable checks that a second copy that cannot be read
// whole puts what came before the failure, and is not marked.
//
//	tests: Run
//	behaviour: does not mark a second copy that fails part way
//	anti-test of: TestMarkPerOrigin
//	ft:id=karl.collect.copies.whole_copy_unreadable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestWholeCopyUnreadable(t *testing.T) {
	t.Parallel()
	s := database(t)
	ran(t, s, [4]int{1, 0, 1, 0}, copyAt("here", "1", true, "x"))
	ran(t, s, [4]int{1, 0, 0, 1}, copyAt("there", "1", true, "y", "!"))
	holds(t, s, "x", "y")
	name := markName(copyAt("there", "", true))
	if mark, err := s.Mark(t.Context(), name); err != nil || mark != "" {
		t.Fatalf("marked %q, error %v", mark, err)
	}
}
