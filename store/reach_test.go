// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// pointed are made-up index lines, two of them under one ref.
var pointed = []stream.Line{{Ref: 1, Number: 1, Offset: 0, Length: 10},
	{Ref: 2, Number: 2, Offset: 10, Length: 20},
	{Ref: 2, Number: 3, Offset: 30, Length: 5}}

// linesOf looks up refs of a copy, in order of line.
func linesOf(t *testing.T, s *Store, copy string,
	refs ...int64) []stream.Line {
	t.Helper()
	got, err := s.FindLines(t.Context(), copy, refs)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got, func(a, b stream.Line) int {
		return int(a.Number - b.Number)
	})
	return got
}

// reached is the state the store holds for a copy.
func reached(t *testing.T, s *Store, copy string) string {
	t.Helper()
	state, err := s.Reached(t.Context(), copy)
	if err != nil {
		t.Fatal(err)
	}
	return string(state)
}

// TestAReadsReachIsKept saves a state with the last items of a read, and
// gives back the lines indexed for that copy and no other.
//
//	tests: PutReached, AddLines, FindLines, Reached
//	behaviour: keeps how far each copy was read and where its lines are
//	ft:id=karl.store.reach.a_reads_reach_is_kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestAReadsReachIsKept(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	if got := reached(t, s, "made-up one"); got != "" {
		t.Errorf("a state before any read: %q", got)
	}
	for range 2 {
		err := s.AddLines(t.Context(), "made-up one", pointed[:2])
		if err != nil {
			t.Fatal(err)
		}
	}
	added, err := s.PutReached(t.Context(), sess("reach"), lines("reach", 2),
		stream.Reach{Copy: "made-up one", State: []byte("made-up state"),
			Lines: pointed[2:]})
	if err != nil || added != 2 {
		t.Fatalf("added %d: %v", added, err)
	}
	if got := reached(t, s, "made-up one"); got != "made-up state" {
		t.Errorf("state %q", got)
	}
	if got := linesOf(t, s, "made-up one", 2, 9); !slices.Equal(got,
		pointed[1:]) {
		t.Errorf("found %v", got)
	}
	if got := linesOf(t, s, "made-up two", 1, 2); len(got) != 0 {
		t.Errorf("another copy has %v", got)
	}
}

// TestAForgottenCopyHasNothing drops a copy's state and lines together,
// and leaves another copy's.
//
//	tests: Forget
//	behaviour: forgets a copy's state and index together
//	anti-test of: TestAReadsReachIsKept
//	ft:id=karl.store.reach.a_forgotten_copy_has_nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestAForgottenCopyHasNothing(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	for _, copy := range []string{"made-up one", "made-up two"} {
		_, err := s.PutReached(t.Context(), sess("reach"), nil, stream.Reach{
			Copy: copy, State: []byte("made-up state"), Lines: pointed})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Forget(t.Context(), "made-up one"); err != nil {
		t.Fatal(err)
	}
	if reached(t, s, "made-up one") != "" ||
		len(linesOf(t, s, "made-up one", 1, 2)) != 0 {
		t.Error("something of it is left")
	}
	if reached(t, s, "made-up two") == "" ||
		len(linesOf(t, s, "made-up two", 1, 2)) != 3 {
		t.Error("the other copy lost its own")
	}
}

// breaking makes every write of a state fail.
const breaking = `
CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql
	AS 'BEGIN RAISE EXCEPTION ''made-up failure''; END';
CREATE TRIGGER refuse BEFORE UPDATE ON reaches
	FOR EACH ROW EXECUTE FUNCTION refuse();`

// TestAStateIsSavedWithItsEventsOrNotAtAll stores no event when the state
// cannot be written, so that neither can be ahead of the other.
//
//	tests: PutReached
//	behaviour: commits a read's last events and its state together
//	anti-test of: TestAReadsReachIsKept
//	ft:id=karl.store.reach.a_state_is_saved_with_its_events_or_not
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestAStateIsSavedWithItsEventsOrNotAtAll(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	pgtest.Execute(t, url, breaking)
	_, err := s.PutReached(t.Context(), sess("reach"), lines("reach", 2),
		stream.Reach{Copy: "made-up one", State: []byte("made-up state"),
			Lines: pointed})
	if err == nil {
		t.Fatal("saved past a failing state")
	}
	put(t, s, 2, sess("reach"), lines("reach", 2)...)
	if reached(t, s, "made-up one") != "" ||
		len(linesOf(t, s, "made-up one", 1, 2)) != 0 {
		t.Error("part of the reach was kept")
	}
}

// TestAClosedStoreSaysSoOfAReach gives an error from each call once the
// store is closed.
//
//	tests: Reached, Forget, FindLines, AddLines, PutReached, Lapse
//	behaviour: reports a failure to read or write a copy's reach
//	ft:id=karl.store.reach.a_closed_store_says_so
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestAReadsReachIsKept
//	added: 2026-12-23
func TestAClosedStoreSaysSoOfAReach(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	s.Close()
	ctx := context.Background()
	_, reached := s.Reached(ctx, "made-up")
	_, find := s.FindLines(ctx, "made-up", []int64{1})
	_, puts := s.PutReached(ctx, sess("reach"), nil, stream.Reach{})
	for i, err := range []error{reached, find, puts, s.Lapse(ctx, base),
		s.Forget(ctx, "made-up"), s.AddLines(ctx, "made-up", pointed)} {
		if err == nil {
			t.Errorf("call %d said nothing", i)
		}
	}
}

// TestWhatWasLastWrittenLongAgoIsDropped drops the state and lines of
// copies written before the time given, and of one never wholly read.
//
//	tests: Lapse
//	behaviour: drops what was kept for files last written before a time
//	ft:id=karl.store.reach.what_was_written_long_ago_is_dropped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestWhatWasLastWrittenLongAgoIsDropped(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	edge := minute(100)
	written := map[string]time.Time{"before": edge.Add(-time.Microsecond),
		"at": edge, "after": edge.Add(time.Microsecond)}
	for copy, at := range written {
		_, err := s.PutReached(t.Context(), sess("reach"), nil,
			stream.Reach{Copy: copy, State: []byte("made-up state"),
				Lines: pointed, Modified: at})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := s.AddLines(t.Context(), "read part way", pointed)
	if err == nil {
		err = s.Lapse(t.Context(), edge)
	}
	if err != nil {
		t.Fatal(err)
	}
	for copy, kept := range map[string]bool{"before": false, "at": true,
		"after": true, "read part way": false} {
		if got := len(linesOf(t, s, copy, 1, 2)); got != 0 != kept {
			t.Errorf("%s: %d lines, kept %v", copy, got, kept)
		}
		if got := reached(t, s, copy) != ""; got != kept {
			t.Errorf("%s: state %v, want %v", copy, got, kept)
		}
	}
}
