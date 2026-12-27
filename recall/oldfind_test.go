// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// The old find holds every match, ranks them all and groups them all. It is
// plain to read and takes memory in proportion to the matches, which makes
// it what the walks are held to, and no more than that.

// ranked is a match as the old find orders it.
type ranked struct {
	id    int64
	hit   search.Hit
	cover int64
	score int64
	note  note
}

// better puts the better match first. Of a tie the newer comes first, the
// undated last, and then it goes by ref.
func better(a, z ranked) int {
	return cmp.Or(cmp.Compare(z.cover, a.cover),
		cmp.Compare(z.score, a.score),
		cmp.Compare(z.note.at, a.note.at),
		bytes.Compare(a.note.ref[:], z.note.ref[:]))
}

// every is every match of a query, best first, with its note.
func (r *Recall) every(query string) ([]ranked, *state) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	st := r.cur
	var parts []*search.Part
	for _, p := range st.pieces {
		parts = append(parts, p.part)
	}
	hits, err := search.Across(st.index, parts, query, st.live()+1)
	if err != nil {
		panic(err)
	}
	var list []ranked
	for _, h := range hits {
		n, _ := st.lookup(h.ID)
		list = append(list, ranked{id: h.ID, hit: h, note: n,
			cover: billionths(h.Cover), score: billionths(h.Score)})
	}
	slices.SortFunc(list, better)
	return list, st
}

// counted is the old answer's counts, and the matches the span takes.
func counted(
	list []ranked, st *state, span stream.Span, asks []string,
) (Answer, []ranked, store.Tally) {
	ids, notes := make([]int64, len(list)), make([]note, len(list))
	for i, m := range list {
		ids[i], notes[i] = m.id, m.note
	}
	kept, tally := st.narrow(ids, notes, span)
	a := Answer{Total: len(kept), Damaged: st.skipped()}
	a.Helpers, a.Unsigned = leftOut(st, ids, notes, span, len(kept))
	var taken []ranked
	var has uint64
	for _, m := range list {
		if len(taken) < len(kept) && kept[len(taken)] == m.id {
			taken = append(taken, m)
			has |= m.hit.Has
			a.Complete = a.Complete ||
				search.All(m.hit.Has, len(asks))
		}
	}
	a.Absent = lacking(asks, has)
	return a, taken, tally
}

// leftOut counts what a span leaves out that an answer mentions: matches
// only subagents have, and those of no known sender.
func leftOut(
	st *state, ids []int64, notes []note, span stream.Span, kept int,
) (helpers, unsigned int) {
	if !span.Subs {
		subs := span
		subs.Subs = true
		all, _ := st.narrow(ids, notes, subs)
		helpers = len(all) - kept
	}
	if slices.Contains(span.Said, stream.Person) &&
		!slices.Contains(span.Said, stream.Unknown) {
		span.Said = []stream.Speaker{stream.Unknown}
		none, _ := st.narrow(ids, notes, span)
		unsigned = len(none)
	}
	return helpers, unsigned
}

// oldFind answers a query with words as find did when it held every match.
// It takes it that no event has gone from the store since the last follow.
func (r *Recall) oldFind(
	ctx context.Context, query string, span stream.Span, limit int,
) (Answer, error) {
	switch {
	case strings.TrimSpace(query) != "":
	case len(span.Said) > 0:
		return r.oldSaid(ctx, span, limit)
	default:
		return r.Find(ctx, query, span, limit)
	}
	list, st := r.every(query)
	a, taken, tally := counted(list, st, span, search.Asks(query))
	all := make([]member, len(taken))
	for i, m := range taken {
		all[i] = member{m.id, i, m.note}
	}
	groups := moments(all)
	a.Moments = len(groups)
	err := r.oldLines(ctx, &a, fold(groups), taken, st,
		search.Asks(query), limit)
	if a.Moments > given(a.Found) {
		a.Tally = tally
	}
	return a, err
}

// oldLines reads the best of the first groups, and explains each.
func (r *Recall) oldLines(
	ctx context.Context, a *Answer, groups [][]moment, taken []ranked,
	st *state, asks []string, limit int,
) error {
	for _, group := range groups[:min(len(groups), max(limit, 0))] {
		got, err := r.store.Get(ctx, []int64{group[0][0].id})
		if err != nil {
			return err
		}
		f := shown(got[0], group)
		m := taken[group[0][0].rank]
		f.Score, f.Matched = m.hit.Score, m.hit.Matched
		f.Lacks = lacking(asks, m.hit.Has)
		f.Snippet = Snippet(f.Event, m.hit.Matched, snippetBytes)
		if s := m.note.session; s >= 0 {
			f.Session = st.sessions[s]
		}
		a.Found = append(a.Found, f)
	}
	return nil
}

// oldSaid answers an empty query for some speakers' words as find did when
// it listed every turn.
func (r *Recall) oldSaid(
	ctx context.Context, span stream.Span, limit int,
) (Answer, error) {
	list, st := r.allTurns()
	a, taken, tally := counted(list, st, span, nil)
	slices.SortFunc(taken, func(a, z ranked) int {
		return dated{a.id, a.note.at, a.note.ref}.newer(
			dated{z.id, z.note.at, z.note.ref})
	})
	most := min(max(limit, 0)*perMoment, batchSize)
	ids := make([]int64, 0, most)
	for _, m := range taken[:min(len(taken), most)] {
		ids = append(ids, m.id)
	}
	got, err := r.store.Get(ctx, ids)
	if err != nil {
		return Answer{}, err
	}
	heard := Answer{Total: a.Total, Damaged: a.Damaged,
		Unsigned: a.Unsigned}
	if heard.newest(got, limit) < heard.Total {
		heard.Tally = tally
	}
	heard.quote()
	return heard, nil
}

// allTurns are every turn with a speaker, with its note.
func (r *Recall) allTurns() ([]ranked, *state) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	st := r.cur
	var list []ranked
	add := func(id int64, n note) {
		if n.by != stream.NoSpeaker {
			list = append(list, ranked{id: id, note: n})
		}
	}
	for id, n := range st.docs {
		add(id, n)
	}
	for _, p := range st.pieces {
		p.each(add)
	}
	return list, st
}
