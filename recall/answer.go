package recall

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"runtime/debug"
	"slices"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// walkers is how many questions whose matches must be walked are answered at
// a time. Each takes memory in proportion to its matches, so that the rest
// wait their turn and the ceiling holds for all of them together.
const walkers = 1

// large is how many matches make an answer whose memory is worth giving
// back as soon as it is given.
const large = 100_000

// turn waits for a turn to walk, and gives what ends it.
func (r *Recall) turn(ctx context.Context) (done func(), err error) {
	select {
	case r.turns <- struct{}{}:
		return func() { <-r.turns }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// gathered is what the walks of a question leave.
type gathered struct {
	answer   Answer
	tally    store.Tally
	asks     []string
	sessions []string
	walk     *walk
	groups   []*group
}

// gather walks the matches of a query, over a snapshot of the index.
func (r *Recall) gather(
	ctx context.Context, query string, span stream.Span, limit int,
) (*gathered, error) {
	st := r.snapshot(query)
	defer st.release()
	r.walking()
	g := &gathered{asks: search.Asks(query), sessions: st.sessions,
		walk: &walk{st: st, between: r.walking,
			lookups: span.Lookups}}
	for _, p := range st.pieces {
		g.walk.parts = append(g.walk.parts, p.part)
	}
	err := segment.Guard(func() error {
		return g.walked(ctx, span, limit)
	})
	return g, r.faulted(err)
}

// walked makes the walks, and counts what they find.
func (g *gathered) walked(
	ctx context.Context, span stream.Span, limit int,
) error {
	w := g.walk
	if err := w.place(); err != nil {
		return err
	}
	w.span(span)
	done := measure.Stage(ctx, "search")
	err := w.count(len(g.asks))
	done()
	if err != nil {
		return err
	}
	w.between()
	defer measure.Stage(ctx, "group")()
	w.cut()
	if err := w.rank(); err != nil {
		return err
	}
	g.groups = w.chosen(max(limit, 0))
	if err := w.collect(g.groups); err != nil {
		return err
	}
	g.counted()
	return w.err
}

// counted writes the counts of the walks into the answer.
func (g *gathered) counted() {
	w := g.walk
	g.answer = Answer{Total: w.total, Moments: len(w.best),
		Damaged: w.st.damaged, Unsigned: w.nameless,
		Complete: w.complete, Absent: lacking(g.asks, w.has),
		Rereading: w.st.rereading, Lookups: w.left}
	if w.helpers != nil {
		g.answer.Helpers = w.more - w.total
	}
	g.tally = w.tally.tally(w.takes)
}

// match answers a query with words.
func (r *Recall) match(
	ctx context.Context, query string, span stream.Span, limit int,
) (Answer, error) {
	done, err := r.turn(ctx)
	if err != nil {
		return Answer{}, err
	}
	defer done()
	r.searching.Add(1)
	defer r.searching.Add(-1)
	g, err := r.gather(ctx, query, span, limit)
	if err != nil {
		return Answer{}, err
	}
	measure.Add(ctx, "matches", int64(g.walk.found))
	if g.walk.found >= large {
		defer debug.FreeOSMemory()
	}
	err = r.give(ctx, g)
	if g.answer.Moments > given(g.answer.Found) {
		g.answer.Tally = g.tally
	}
	return g.answer, err
}

// leader is the match that stands for a group when all is well.
func (g *group) leader() (*earlyMoment, candidate) {
	return g.first[0], g.first[0].members[0]
}

// give reads the line of each group shown: all at once, or if one of them
// has gone or is damaged, each by itself.
func (r *Recall) give(ctx context.Context, g *gathered) error {
	defer measure.Stage(ctx, "get")()
	for some := range slices.Chunk(g.groups, batchSize) {
		ids := make([]int64, len(some))
		for i, one := range some {
			_, c := one.leader()
			ids[i] = c.id
		}
		got, err := r.store.Get(ctx, ids)
		if unread(err) {
			err = r.each(ctx, g, some)
		} else if err == nil {
			for i, s := range got {
				k, c := some[i].leader()
				g.line(some[i], k, c, s, gone{})
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// gone are the matches of a group found to be no longer there.
type gone struct {
	// ids are theirs, at their times by moment, and said how many say
	// what the group does.
	ids     map[int64]bool
	at      map[int][]int64
	said    int
	emptied int
}

// each reads groups one at a time.
func (r *Recall) each(
	ctx context.Context, g *gathered, some []*group,
) error {
	for _, one := range some {
		if err := r.stoodFor(ctx, g, one); err != nil {
			return err
		}
	}
	return nil
}

// stoodFor reads the best of a group that is still there, if any of those
// kept is. What has gone is taken off the answer's counts.
func (r *Recall) stoodFor(
	ctx context.Context, g *gathered, one *group,
) error {
	lost := gone{ids: map[int64]bool{}, at: map[int][]int64{}}
	for _, k := range one.first {
		for _, c := range k.members {
			got, err := r.store.Get(ctx, []int64{c.id})
			if err == nil {
				g.line(one, k, c, got[0], lost)
				return nil
			}
			if !unread(err) {
				return err
			}
			damaged := errors.Is(err, store.ErrDamaged)
			g.lose(&lost, one, k, c, damaged)
		}
	}
	return nil
}

// lose takes a match that has gone off the counts.
func (g *gathered) lose(
	lost *gone, one *group, k *earlyMoment, c candidate, damaged bool,
) {
	if damaged {
		g.answer.Damaged++
	}
	g.answer.Total--
	lost.ids[c.id] = true
	lost.at[k.moment] = append(lost.at[k.moment], c.at)
	if c.words == one.words {
		lost.said++
	}
	if len(lost.at[k.moment]) == k.count {
		g.answer.Moments--
		lost.emptied++
	}
}

// line adds the line of a group, which the match c of its moment k stands
// for.
func (g *gathered) line(
	one *group, k *earlyMoment, c candidate, s store.Stored, lost gone,
) {
	first, last := g.walk.bounds(k, lost.at[k.moment])
	f := Found{Stored: s, Score: c.score, Matched: c.matched,
		Lacks:   lacking(g.asks, c.has),
		Matches: k.count - len(lost.at[k.moment]),
		Repeats: one.moments - 1 - lost.emptied,
		First:   when(first), Last: when(last)}
	f.Snippet = Snippet(f.Event, c.matched, snippetBytes)
	if c.session >= 0 {
		f.Session = g.sessions[c.session]
	}
	g.walk.also(&f, one, c, lost)
	g.answer.Found = append(g.answer.Found, f)
}

// bounds are the first and last times of a moment, less those of matches
// gone.
func (w *walk) bounds(k *earlyMoment, lost []int64) (first, last int64) {
	if len(lost) == 0 || k.session < 0 {
		return k.first, k.last
	}
	times, starts := w.times[k.session], w.starts[k.session]
	i := k.moment - w.base[k.session]
	end := len(times)
	if i+1 < len(starts) {
		end = starts[i+1]
	}
	left := slices.Clone(times[starts[i]:end])
	for _, at := range lost {
		if j, ok := slices.BinarySearch(left, at); ok {
			left = slices.Delete(left, j, j+1)
		}
	}
	return left[0], left[len(left)-1]
}

// also gives the other places that say exactly what a line does.
func (w *walk) also(f *Found, one *group, c candidate, lost gone) {
	if c.words != one.words {
		return
	}
	for _, x := range one.others {
		if x.id != c.id && !lost.ids[x.id] && len(f.Also) < alsoMost {
			ref := hex.EncodeToString(x.ref[:])
			said := Said{ID: x.id, Ref: ref, Time: when(x.at)}
			f.Also = append(f.Also, said)
		}
	}
	f.More = max(one.said-1-lost.said-len(f.Also), 0)
}

// newestSaid are the newest of some speakers' words in a span, as the index
// has them, and the counts of all of them.
type newestSaid struct {
	// top are the newest, newest first and the undated last.
	top []dated
	Answer
	tally store.Tally
}

// dated is a turn as it is ordered by time.
type dated struct {
	id  int64
	at  int64
	ref digest
}

// newer puts the newer first and the undated last, and then goes by ref.
func (a dated) newer(z dated) int {
	return cmp.Or(cmp.Compare(z.at, a.at),
		compareRefs(a.ref, z.ref))
}
