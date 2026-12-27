// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"pgregory.net/rapid"
)

// free fails unless nothing holds the index still, so that a writer would
// not wait, nor anyone behind it.
func free(t *testing.T, r *Recall) {
	t.Helper()
	if !r.mu.TryLock() {
		t.Fatal("a walk holds the index, so a writer would wait for it")
	}
	r.mu.Unlock()
}

// arrivals has a writer and then questions come while a walk is under way.
// Those asked need the index and no turn to walk, which walks take one at
// a time.
func arrivals(t *testing.T, p *past, r *Recall, word string) {
	t.Helper()
	ctx := context.Background()
	free(t, r)
	p.in("two", "teal "+word)
	follow(t, r)
	_, err := r.Unreadable(ctx, stream.Span{})
	latest, err2 := r.Find(ctx, "", stream.Span{}, 1)
	named := r.Called()
	if err != nil || err2 != nil || len(latest.Found) != 1 || len(named) != 0 {
		t.Error("asked meanwhile:", err, err2, len(latest.Found), named)
	}
	free(t, r)
}

// TestAWalkHoldsUpNoOne follows new events and asks another question from
// inside a walk, which answers as of when it began.
//
//	tests: Recall.Find, Recall.gather, Recall.said, state.snapshot
//	behaviour: a writer does not wait for a walk, nor a question for either
//	ft:id=karl.recall.snapshot.holds_up_no_one
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestWalksSeeOneState
//	added: 2026-12-23
func TestAWalkHoldsUpNoOne(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("teal duck", "teal wing")
	r := opened(t, p.store, indexPath(t))
	follow(t, r)
	typed := stream.Span{Said: []stream.Speaker{stream.Person}}
	for _, c := range []struct {
		query string
		span  stream.Span
		had   int
	}{{"teal", stream.Span{}, 2}, {"", typed, 3}} {
		walks := 0
		r.walking = func() {
			walks++
			r.walking = func() {}
			arrivals(t, p, r, "bird")
		}
		during := asked(t, r, c.query, c.span, 9).Total
		after := asked(t, r, c.query, c.span, 9).Total
		if walks != 1 || during != c.had || after != c.had+1 {
			t.Errorf("%q walked %d times: %d then %d", c.query, walks,
				during, after)
		}
	}
}

// walkedOut is all that the walks of a question give.
type walkedOut struct {
	Answer   Answer
	Tally    store.Tally
	Sessions []string
	Groups   []*group
}

// gathering walks a question, and reads none of the lines.
func gathering(
	t fatal, r *Recall, query string, span stream.Span, limit int,
) walkedOut {
	g, err := r.gather(context.Background(), query, span, limit)
	if err != nil {
		t.Fatal(err)
	}
	return walkedOut{g.answer, g.tally, slices.Clone(g.sessions), g.groups}
}

// TestWalksSeeOneState changes a history in every way while it is being
// walked, both in an index of segments and in one held in memory, and
// holds what the walks give to what they gave with nothing changing.
//
//	tests: state.snapshot, piece.hold, piece.own, state.own, roster.held
//	behaviour: every walk of a question sees the state as it was asked
//	anti-test of: TestAWalkHoldsUpNoOne
//	ft:id=karl.recall.snapshot.one_state
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestWalksSeeOneState(t *testing.T) {
	t.Parallel()
	h := cutUp(t)
	model := modelled(t, h.store, filepath.Join(t.TempDir(), "m"))
	all, moved := append(slices.Clone(changes), more...), 0
	rapid.Check(t, func(rt *rapid.T) {
		words := h.spoken()
		query := strings.Join(rapid.SliceOfN(rapid.SampledFrom(words), 1,
			3).Draw(rt, "query"), " ")
		span, limit := h.drawSpan(rt), rapid.IntRange(1, 12).Draw(rt, "n")
		change := func() {
			rapid.SampledFrom(all).Draw(rt, "change")(h, rt)
			follow(t, h.recall)
			keptUp(rt, model)
		}
		for _, r := range []*Recall{h.recall, model} {
			want := gathering(rt, r, query, span, limit)
			r.walking = change
			got := gathering(rt, r, query, span, limit)
			r.walking = func() {}
			if !reflect.DeepEqual(got, want) {
				rt.Fatalf("%q in %+v\ngot  %+v\nwant %+v", query, span,
					got, want)
			}
			if !reflect.DeepEqual(gathering(rt, r, query, span, limit),
				want) {
				moved++
			}
		}
	})
	if moved == 0 {
		t.Error("nothing that was changed made a difference")
	}
}
