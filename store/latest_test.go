// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	"pgregory.net/rapid"
)

// latestOf reads the latest events of a span.
func latestOf(
	t testing.TB, s *Store, span stream.Span, limit int,
) ([]Stored, Tally) {
	t.Helper()
	got, tally, err := s.Latest(t.Context(), span, limit)
	if err != nil {
		t.Fatal(err)
	}
	return got, tally
}

// backwards is what Latest should give: a span's timed events, last first.
func backwards(span []Stored, limit int) []string {
	var want []Stored
	for _, e := range slices.Backward(span) {
		if !e.Time.IsZero() && len(want) < limit {
			want = append(want, e)
		}
	}
	return names(want)
}

// undatedByHand counts, the slow way, what a span's times would leave out
// for having no time.
func undatedByHand(t *testing.T, s *Store, span stream.Span) int {
	t.Helper()
	span.From, span.To, span.Roles = time.Time{}, time.Time{}, nil
	n := 0
	for _, e := range spanned(t, s, span) {
		if e.Time.IsZero() {
			n++
		}
	}
	return n
}

// TestLatestIsSpanBackwards compares the two, and the tally with a count by
// hand, over made up worlds and spans.
//
//	tests: Store.Latest
//	behaviour: gives a span's timed events last first, with its tally
//	ft:id=karl.store.latest.latest_is_span_backwards
//	ft:role=property
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestLatestIsSpanBackwards(t *testing.T) {
	t.Parallel()
	for seed := range uint64(seeds) {
		s := world(t, seed)
		rapid.Check(t, func(r *rapid.T) {
			span := anySpan(r)
			limit := rapid.IntRange(0, 50).Draw(r, "limit")
			whole := spanned(t, s, span)
			got, tally := latestOf(t, s, span, limit)
			if want := backwards(whole, limit); !slices.Equal(names(got), want) {
				r.Fatalf("span %+v: got %q, want %q", span, names(got), want)
			}
			byHand := tallyByHand(whole, followedKeys(t, s, span))
			byHand.Undated = undatedByHand(t, s, span)
			if fmt.Sprint(tally) != fmt.Sprint(byHand) {
				r.Fatalf("span %+v: tally %v, want %v", span, tally, byHand)
			}
		})
	}
}

// TestLatestOfOneSession goes back by position, though the times disagree,
// and leaves out the event with no time while counting it.
//
//	tests: Store.Latest
//	behaviour: goes back by position through one session
//	ft:id=karl.store.latest.latest_of_one_session
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestLatestOfOneSession(t *testing.T) {
	t.Parallel()
	s := uneven(t)
	got, tally := latestOf(t, s, stream.Span{Who: called("ada")}, 9)
	keys(t, got, "x:4", "x:2", "x:1")
	want := Tally{
		Who:       []Count{{"ada", 5}},
		Months:    []Count{{"2001-02", 3}, {"", 2}},
		Platforms: []Count{{"claude", 5}},
		Undated:   2,
	}

	if fmt.Sprint(tally) != fmt.Sprint(want) || len(got[0].Held) != 1 {
		t.Errorf("tally %v, held %v", tally, got[0].Held)
	}
	got, _ = latestOf(t, s, stream.Span{From: base}, 2)
	keys(t, got, "x:2", "x:4")
}

// TestLatestOfNothing is content with an empty span.
//
//	tests: Store.Latest
//	behaviour: gives nothing for an empty span
//	anti-test of: TestLatestOfOneSession
//	ft:id=karl.store.latest.latest_of_nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestLatestOfNothing(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	for _, span := range []stream.Span{
		{}, {Who: called("ada")}, {From: base},
	} {
		got, tally := latestOf(t, s, span, 5)
		if len(got) != 0 || len(tally.Who) != 0 || len(tally.Months) != 0 {
			t.Errorf("%+v gave %v, %v", span, got, tally)
		}
	}
}
