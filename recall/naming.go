package recall

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// Asked is a question of which calls named a path.
type Asked struct {
	// Path is what was named. A shorter one finds longer ones that end
	// with it.
	Path string
	// Tool keeps only the calls of one tool, when it is not empty.
	Tool string
	// Mentions also gives the calls that only mention the path, which
	// are otherwise counted and no more.
	Mentions bool
}

// Naming is what a span has of the calls that name a path. Every call is
// one thing done, so none is folded into another.
type Naming struct {
	// Calls are the newest, newest first and the undated last.
	Calls []Call
	// Total counts all of them in the span: those that act on the path,
	// and with Mentions those that only mention it too.
	Total int
	// Mentions counts those that only mention it, by the tool asked for.
	Mentions int
	// Tally breaks the Total down by who and by month.
	Tally store.Tally
	// Tools counts them by tool, whatever tool was asked for.
	Tools []store.Count
	// Placed counts those of the Total that write it without its whole
	// path, and are known by the directory they ran in.
	Placed int
	// Unsure counts, by how it is written, the calls that may mean the
	// path and cannot be placed. They are not in the Total.
	Unsure []store.Count
	// Undated counts calls left out because the span has a time and they
	// have none.
	Undated int
	// Damaged counts events that could not be read, any of which may have
	// been a call that names it.
	Damaged int
	// Behind says the store has moved on from what was followed.
	Behind bool
	// Rereading says part of the index was being read again, so that
	// calls may be missing.
	Rereading bool
	// Lookups counts the calls left out for only looking into history.
	Lookups int
}

// Call is a call that names the path.
type Call struct {
	store.Stored
	// Mention says it only mentions the path, and does not act on it.
	Mention bool
}

// How surely a call names a path, the surer the greater.
const (
	maybe = iota + 1
	placed
	spelledOut
)

// wanted is a path as it was asked for.
type wanted struct {
	path string
	// whole says it starts at the root, so only itself will do.
	whole bool
}

// is reports whether a path is the one wanted.
func (w wanted) is(p string) bool {
	return p == w.path || !w.whole && strings.HasSuffix(p, "/"+w.path)
}

// use is one call that names, or may name, the path.
type use struct {
	id    int64
	how   int
	acted bool
	tool  string
	// as is how the path is written, when it may not be the one.
	as   string
	note note
}

// rank orders the ways one call names a path. A way that is sure beats one
// that is not, then acting beats mentioning, then writing beats placing.
func (u use) rank() int {
	n := 0
	if u.how > maybe {
		n += 4
	}
	if u.acted {
		n += 2
	}
	if u.how == spelledOut {
		n++
	}
	return n
}

// Naming finds the calls in a span that name a path, and gives at most
// limit of them.
func (r *Recall) Naming(
	ctx context.Context, asked Asked, span stream.Span, limit int,
) (n Naming, err error) {
	ctx, m := measure.Begin(ctx, "recall.naming")
	defer m.End(&err)
	measure.Note(ctx, "path", asked.Path)
	measure.Note(ctx, "tool", asked.Tool)
	noteSpan(ctx, span)
	rest, _ := homed(tidy(asked.Path))
	if rest == "" {
		return n, nil
	}
	finished, err := r.turn(ctx)
	if err != nil {
		return Naming{}, err
	}
	defer finished()
	r.searching.Add(1)
	defer r.searching.Add(-1)
	found, err := r.lookFor(ctx, wanted{rest, path.IsAbs(rest)})
	if err != nil {
		return Naming{}, r.faulted(err)
	}
	n.Damaged, n.Rereading = found.damaged, found.rereading
	q := question{r: r, st: found.st, asked: asked, span: span, n: &n}
	if err := q.answer(ctx, found, limit); err != nil {
		return Naming{}, fmt.Errorf("recall: naming: %w", err)
	}
	measure.Add(ctx, "matches", int64(n.Total))
	measure.Add(ctx, "lines", int64(len(n.Calls)))
	return n, nil
}

// looked is what the index has of a path.
type looked struct {
	// st is the state it was looked up in.
	st *state
	// sure are the calls that name it, and unsure those that may.
	sure, unsure []use
	// last and generation say how far the index had read.
	last, generation int64
	damaged          int
	rereading        bool
}

// lookFor looks a path up.
func (r *Recall) lookFor(ctx context.Context, w wanted) (looked, error) {
	defer measure.Stage(ctx, "look")()
	r.mu.RLock()
	defer r.mu.RUnlock()
	st := r.cur
	got := looked{st: st, last: st.last, generation: st.generation,
		damaged: st.skipped(), rereading: len(st.holes) > 0}
	err := segment.Guard(func() error {
		st.lookIn(st.named(path.Base(w.path)), w, &got)
		return nil
	})
	return got, err
}

// lookIn sorts the calls that name paths ending as the wanted one does into
// those that name it and those that may.
func (st *state) lookIn(all namings, w wanted, got *looked) {
	found := map[int64]use{}
	for _, written := range all.inOrder() {
		st.match(w, written, all, found)
	}
	for _, id := range slices.Sorted(maps.Keys(found)) {
		u := found[id]
		c := all.callers[id]
		u.id, u.tool, u.note = id, st.paths.tools.all[c.tool], c.note
		if u.how == maybe {
			got.unsure = append(got.unsure, u)
		} else {
			got.sure = append(got.sure, u)
		}
	}
}

// match notes in found how each call that writes a path one way names the
// wanted one, if it does.
func (st *state) match(
	w wanted, spelt string, all namings, found map[int64]use,
) {
	entries := all.written[spelt]
	better := func(entry namedBy, how int) {
		u := use{how: how, acted: entry.acted, as: spelt}
		if had, ok := found[entry.id]; !ok || u.rank() > had.rank() {
			found[entry.id] = u
		}
	}
	if w.is(spelt) {
		for _, entry := range entries {
			better(entry, spelledOut)
		}
		return
	}
	if path.IsAbs(spelt) {
		return
	}
	// What is left of it could be the end of the wanted path, wherever
	// the call was.
	rest, away := homed(spelt)
	for strings.HasPrefix(rest, "../") {
		rest = rest[len("../"):]
	}
	could := strings.HasSuffix(w.path, "/"+rest)
	for _, entry := range entries {
		c := all.callers[entry.id]
		dir := st.paths.where(c.caller, c.note.session)
		switch {
		case away || !path.IsAbs(dir):
			if could {
				better(entry, maybe)
			}
		case w.is(path.Join(dir, spelt)):
			better(entry, placed)
		}
	}
}

// question is a naming being answered.
type question struct {
	r     *Recall
	st    *state
	asked Asked
	span  stream.Span
	n     *Naming
}

// answer fills the naming from what was looked up.
func (q question) answer(
	ctx context.Context, found looked, limit int,
) error {
	if err := q.behind(ctx, found); err != nil {
		return err
	}
	in := q.listed(ctx, found.sure)
	q.unsure(ctx, found.unsure)
	slices.SortFunc(in, newer)
	return q.calls(ctx, in, limit)
}

// behind says whether the store has calls the index has not read, or has
// lost events since the index was made.
func (q question) behind(ctx context.Context, found looked) error {
	defer measure.Stage(ctx, "behind")()
	now, err := q.r.store.Generation(ctx)
	if err != nil {
		return err
	}
	got, err := q.r.store.After(ctx, found.last, 1, stream.Call)
	gone, err := lost(err)
	q.n.Behind = now != found.generation || len(got)+len(gone) > 0
	return err
}

// among keeps the uses whose events the span takes in, with a tally.
func (q question) among(
	ctx context.Context, from []use, span stream.Span,
) ([]use, store.Tally) {
	if len(from) == 0 {
		return nil, store.Tally{}
	}
	defer measure.Stage(ctx, "narrow")()
	ids, notes := make([]int64, len(from)), make([]note, len(from))
	for i, u := range from {
		ids[i], notes[i] = u.id, u.note
	}
	q.r.mu.RLock()
	defer q.r.mu.RUnlock()
	kept, tally := q.st.narrow(ids, notes, span)
	in := make([]use, 0, len(kept))
	at := 0
	for _, id := range kept {
		for from[at].id != id {
			at++
		}
		in = append(in, from[at])
	}
	return in, tally
}

// listed counts the calls to be listed, and gives those the span takes in:
// those that act on the path, or all that name it when mentions are asked.
func (q question) listed(ctx context.Context, sure []use) []use {
	var mentioned []use
	if !q.asked.Mentions {
		mentioned = slices.DeleteFunc(slices.Clone(sure), acting)
		sure = slices.DeleteFunc(sure, mention)
	}
	if !q.span.Lookups {
		sure, mentioned = q.unlooked(ctx, sure, mentioned)
	}
	in, tally := q.among(ctx, sure, q.span)
	q.n.Tools = byValue(in, func(u use) string { return u.tool })
	if q.asked.Tool != "" {
		sure = slices.DeleteFunc(sure, q.otherTool)
		mentioned = slices.DeleteFunc(mentioned, q.otherTool)
		in, tally = q.among(ctx, sure, q.span)
	}
	q.n.Total, q.n.Tally = len(in), tally
	q.count(in)
	only, _ := q.among(ctx, mentioned, q.span)
	q.n.Mentions += len(only)
	q.undated(ctx, sure)
	return in
}

// unlooked takes out the calls that only looked into history, counting
// those that would have been listed.
func (q question) unlooked(
	ctx context.Context, sure, mentioned []use,
) ([]use, []use) {
	var out []use
	for _, u := range sure {
		if u.note.lookup && (q.asked.Tool == "" || !q.otherTool(u)) {
			out = append(out, u)
		}
	}
	left, _ := q.among(ctx, out, q.span)
	q.n.Lookups = len(left)
	sure = slices.DeleteFunc(sure, onlyLooking)
	return sure, slices.DeleteFunc(mentioned, onlyLooking)
}

// onlyLooking picks out the uses by calls that only looked into history.
func onlyLooking(u use) bool { return u.note.lookup }

// count notes how many of those listed were placed, or only mention it.
func (q question) count(in []use) {
	for _, u := range in {
		if u.how == placed {
			q.n.Placed++
		}
		if !u.acted {
			q.n.Mentions++
		}
	}
}

// acting picks out the uses that act on the path.
func acting(u use) bool { return u.acted }

// mention picks out those that only mention it.
func mention(u use) bool { return !u.acted }

// otherTool picks out the uses by a tool not asked for.
func (q question) otherTool(u use) bool { return u.tool != q.asked.Tool }

// newer puts the newer first and the undated last, and then goes by ref.
func newer(a, z use) int {
	return cmp.Or(cmp.Compare(z.note.at, a.note.at),
		bytes.Compare(a.note.ref[:], z.note.ref[:]))
}

// undated counts the calls a timed span leaves out for having no time.
func (q question) undated(ctx context.Context, sure []use) {
	span := q.span
	if span.From.IsZero() && span.To.IsZero() {
		return
	}
	var none []use
	for _, u := range sure {
		if u.note.at == untimed {
			none = append(none, u)
		}
	}
	span.From, span.To = stream.Span{}.From, stream.Span{}.To
	in, _ := q.among(ctx, none, span)
	q.n.Undated = len(in)
}

// unsure counts by form the calls that may name the path.
func (q question) unsure(ctx context.Context, unsure []use) {
	if !q.span.Lookups {
		unsure = slices.DeleteFunc(unsure, onlyLooking)
	}
	if q.asked.Tool != "" {
		unsure = slices.DeleteFunc(unsure, q.otherTool)
	}
	if !q.asked.Mentions {
		unsure = slices.DeleteFunc(unsure, mention)
	}
	in, _ := q.among(ctx, unsure, q.span)
	q.n.Unsure = byValue(in, func(u use) string { return u.as })
}

// byValue counts uses by something about them, largest first and then by
// value.
func byValue(in []use, value func(use) string) []store.Count {
	n := map[string]int{}
	for _, u := range in {
		n[value(u)]++
	}
	var counts []store.Count
	for v, count := range n {
		counts = append(counts, store.Count{Value: v, N: count})
	}
	slices.SortFunc(counts, func(a, z store.Count) int {
		return cmp.Or(z.N-a.N, strings.Compare(a.Value, z.Value))
	})
	return counts
}

// calls reads the newest, taking off the totals any that has gone or is
// damaged.
func (q question) calls(ctx context.Context, in []use, limit int) error {
	defer measure.Stage(ctx, "get")()
	for len(in) > 0 && len(q.n.Calls) < limit {
		size := min(limit-len(q.n.Calls), len(in), batchSize)
		some := in[:size]
		in = in[size:]
		ids := make([]int64, size)
		for i, u := range some {
			ids[i] = u.id
		}
		got, err := q.r.store.Get(ctx, ids)
		if err == nil {
			for i, s := range got {
				q.give(s, some[i])
			}
			continue
		}
		if !unread(err) {
			return err
		}
		if err := q.oneByOne(ctx, some); err != nil {
			return err
		}
	}
	return nil
}

// give adds one call to those given.
func (q question) give(s store.Stored, u use) {
	q.n.Calls = append(q.n.Calls, Call{Stored: s, Mention: !u.acted})
}

// oneByOne reads events singly, after reading them together failed.
func (q question) oneByOne(ctx context.Context, some []use) error {
	for _, u := range some {
		got, err := q.r.store.Get(ctx, []int64{u.id})
		switch {
		case err == nil:
			q.give(got[0], u)
		case !unread(err):
			return err
		default:
			q.n.Total--
			if errors.Is(err, store.ErrDamaged) {
				q.n.Damaged++
			}
		}
	}
	return nil
}
