package recall

import (
	"bytes"
	"context"
	"slices"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/stream"
)

// compareRefs orders refs.
func compareRefs(a, z digest) int { return bytes.Compare(a[:], z[:]) }

// said walks every turn, keeping the newest so many of those the span takes
// in and counting all of them.
func (r *Recall) said(
	ctx context.Context, span stream.Span, most int,
) (newestSaid, error) {
	defer measure.Stage(ctx, "search")()
	st := r.snapshot("")
	defer st.release()
	r.walking()
	got := newestSaid{}
	got.Damaged, got.Rereading = st.damaged, st.rereading
	w := &walk{st: st, tally: counts{map[int32]int{}, map[int]int{}}}
	w.span(span)
	each := func(id int64, n note) {
		if n.by != stream.NoSpeaker {
			got.hear(w, id, n, most)
		}
	}
	err := segment.Guard(func() error {
		for id, n := range st.docs {
			each(id, n)
		}
		for _, p := range st.pieces {
			p.each(each)
		}
		return nil
	})
	got.Unsigned, got.tally = w.nameless, w.tally.tally(w.takes)
	return got, r.faulted(err)
}

// hear counts a turn, and keeps it if it is among the newest.
func (got *newestSaid) hear(w *walk, id int64, n note, most int) {
	w.besides(n)
	if !w.takes.takes(n) {
		return
	}
	got.Total++
	w.tally.sets[n.held]++
	w.tally.months[monthOf(n.at)]++
	one := dated{id, n.at, n.ref}
	place, _ := slices.BinarySearchFunc(got.top, one, dated.newer)
	if place < most {
		got.top = slices.Insert(got.top, place, one)
		got.top = got.top[:min(len(got.top), most)]
	}
}
