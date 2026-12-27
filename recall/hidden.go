package recall

import (
	"context"

	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// The newest of a span come from the store, which cannot tell a lookup, so
// those the index knows are counted here, to be taken off, and those given
// are read again to be left out.

// hidden counts the lookups the index has in a span, with their tally, and
// says how far the index has read.
func (r *Recall) hidden(
	span stream.Span,
) (n int, tally store.Tally, last int64, err error) {
	r.mu.RLock()
	st := r.cur.snapshot("")
	last = r.cur.last
	r.mu.RUnlock()
	defer st.release()
	w := &walk{st: st, tally: counts{map[int32]int{}, map[int]int{}}}
	w.span(span)
	count := func(of note) {
		if of.lookup && w.takes.takes(of) {
			n++
			w.tally.sets[of.held]++
			w.tally.months[monthOf(of.at)]++
		}
	}
	err = segment.Guard(func() error {
		for _, of := range st.docs {
			count(of)
		}
		for _, p := range st.pieces {
			for _, i := range p.lookups() {
				if !p.part.Dead(i) {
					count(p.note(i))
				}
			}
		}
		return nil
	})
	return n, w.tally.tally(w.takes), last, r.faulted(err)
}

// lookedUp reports whether an event read from the store is a lookup.
func (r *Recall) lookedUp(s store.Stored) bool {
	if !s.Event.HasCall() {
		return false
	}
	// The words are not wanted here, nor the paths.
	tree, _, ok := parsed(written(s.Event))
	if !ok {
		return false
	}
	reads, looks := looking(s.Event.GetCall().GetTool(), tree)
	if !looks {
		return false
	}
	said := ""
	args, _ := tree.(map[string]any)
	for _, key := range []string{"cwd", "workdir", "Cwd"} {
		if folder, is := args[key].(string); is {
			said = tidy(folder)
		}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return reads.in(r.cur.folderOf(s, said), r.sources)
}

// less takes some counts off others, largest first as they came.
func less(from, off []store.Count) []store.Count {
	taken := map[string]int{}
	for _, c := range off {
		taken[c.Value] = c.N
	}
	left := map[string]int{}
	for _, c := range from {
		if n := c.N - taken[c.Value]; n > 0 {
			left[c.Value] = n
		}
	}
	return sorted(left)
}

// newestShown reads the newest of a span from the store, leaving out what
// only looked into history, and counting it.
func (r *Recall) newestShown(
	ctx context.Context, span stream.Span, events int,
) ([]store.Stored, store.Tally, int, error) {
	if span.Lookups {
		got, tally, err := r.store.Latest(ctx, span, events)
		return got, tally, 0, err
	}
	n, off, last, err := r.hidden(span)
	if err != nil {
		return nil, store.Tally{}, 0, err
	}
	// Lookups take places among the newest, so more are read.
	if n > 0 && events > 0 {
		events = batchSize
	}
	got, tally, err := r.store.Latest(ctx, span, events)
	shown := got[:0]
	for _, s := range got {
		switch {
		case !r.lookedUp(s):
			shown = append(shown, s)
		case s.ID > last:
			// The index has not counted it yet.
			n++
			month := monthName(monthOf(microseconds(s)))
			off.Months = append(off.Months,
				store.Count{Value: month, N: 1})
		}
	}
	tally.Who = less(tally.Who, off.Who)
	tally.Months = less(tally.Months, summed(off.Months))
	tally.Platforms = less(tally.Platforms, off.Platforms)
	return shown, tally, n, err
}

// microseconds is an event's time as a note keeps it.
func microseconds(s store.Stored) int64 {
	if s.Time.IsZero() {
		return untimed
	}
	return s.Time.UnixMicro()
}

// summed adds the counts of one value together.
func summed(all []store.Count) []store.Count {
	n := map[string]int{}
	for _, c := range all {
		n[c.Value] += c.N
	}
	return sorted(n)
}
