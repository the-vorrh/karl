package recall

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
)

// The segments are kept few by merging those of a size, one merge at a
// time, in the follow that makes it due. What has changed of a segment's
// documents is bounded by writing it again once that is much of it.

const (
	// fan is how many segments of a class become one, unit the size
	// below which one is of the lowest class, and cap the most a merged
	// one may be.
	fan       = 8
	unit      = 16 << 20
	mostBytes = 256 << 20
	// stale is how many dead or changed documents a segment may have
	// before it is written again, unless a thirty-second of it is more.
	// Each is kept in memory until then.
	stale = 1000
	// pressed and critical are what memoryShort says when the machine is,
	// and eased how long a merge rests at each pause while it is pressed.
	pressed, critical = 2, 4
	eased             = 2 * time.Millisecond
	// yieldAt is how long a merge waits, at most, each time it finds a
	// search running.
	yieldAt = 50 * time.Millisecond
	// patience is how long one merge may wait in all, for searches and
	// for memory together.
	patience = 10 * time.Second
)

// A merge runs inside Follow, so what it waits, nothing new is followed.
// Pressure can last for hours, so a merge never waits it out: it is given
// up, what it had written is removed, and a later follow makes it.
//
// It is given up rather than finished slowly because slowly is no bound.
// One is not begun while memory is critical, so it is not begun over and
// over. Meanwhile segments pile up, which costs a search a little.

// errShort says a merge was given up, the machine being short of memory.
var errShort = errors.New("recall: merge given up for want of memory")

// waiting is what one merge has waited, and may yet.
type waiting struct {
	left, waited time.Duration
	// pauses counts those at which it waited.
	pauses int64
}

// rest waits so long, or what is left, and says whether any was.
func (w *waiting) rest(d time.Duration) bool {
	if d = min(d, w.left); d <= 0 {
		return false
	}
	time.Sleep(d)
	w.left, w.waited = w.left-d, w.waited+d
	return true
}

// maintain merges what is due, once the store has been followed.
func (r *Recall) maintain(ctx context.Context) error {
	return r.merges(ctx, &pass{
		st: r.current(), writer: true, name: manifestName})
}

// merges makes the merges due, one after another, while there is room for
// them on the disk.
func (r *Recall) merges(ctx context.Context, p *pass) error {
	for len(p.st.holes) == 0 {
		from, to, ok := r.pick(p.st)
		if !ok || ctx.Err() != nil {
			return ctx.Err()
		}
		if !r.room(p.st.pieces[from:to]) {
			measure.Add(ctx, "merges-refused", 1)
			return nil
		}
		if r.short() >= critical {
			measure.Add(ctx, "merges-deferred", 1)
			return nil
		}
		// The manifest says how far the segments reach, so memory
		// is written first.
		if p.st.index.Len() > 0 {
			if err := r.flush(ctx, p); err != nil {
				return err
			}
			continue
		}
		err := r.merge(ctx, p, from, to)
		if errors.Is(err, errShort) {
			measure.Add(ctx, "merges-deferred", 1)
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// pick chooses the segments to merge: one much changed since it was
// written, or else neighbours as the policy says.
func (r *Recall) pick(st *state) (from, to int, ok bool) {
	sizes := make([]int64, len(st.pieces))
	for i, p := range st.pieces {
		count := p.segment().Len()
		gone := count - p.part.Live()
		if p.part.Live() == 0 ||
			gone+len(p.changed) > max(r.stale, count/32) {
			return i, i + 1, true
		}
		sizes[i] = p.size()
	}
	return r.policy.Plan(sizes)
}

// room reports whether merging these leaves the free disk that is to be
// left.
func (r *Recall) room(pieces []*piece) bool {
	if r.free == nil {
		return true
	}
	need := r.minFree
	for _, p := range pieces {
		need += uint64(max(p.size(), 0))
	}
	free, err := r.free()
	return err != nil || free >= need
}

// merge makes one segment of those from the first up to but not including
// the second, and lets them go.
func (r *Recall) merge(
	ctx context.Context, p *pass, from, to int,
) error {
	defer measure.Stage(ctx, "merge")()
	w := &waiting{left: r.patience}
	defer func() {
		measure.Add(ctx, "merge-waits", w.pauses)
		measure.Add(ctx, "merge-waited-ms", w.waited.Milliseconds())
	}()
	m := segment.Merging{Joins: joins(), Pause: r.yield(ctx, w)}
	old := slices.Clone(p.st.pieces[from:to])
	for _, one := range old {
		m.Sources = append(m.Sources, segment.Source{Seg: one.segment(),
			Dead: one.part.Dead, Fields: one.rewritten})
	}
	path := filepath.Join(r.path, segment.Name(r.made.Add(1)))
	s, err := segment.Merge(path, m, r.syncer)
	if err != nil {
		return err
	}
	var made []*piece
	if s != nil {
		one, err := newPiece(s)
		if err != nil {
			s.Release()
			return err
		}
		made = append(made, one)
		measure.Add(ctx, "merged-bytes", one.size())
	}
	measure.Add(ctx, "merges", 1)
	return r.replaced(p, from, to, made)
}

// replaced puts merged segments in place of those they came from, writes
// the manifest and lets the old ones go. A search that holds one keeps it
// until it is done.
func (r *Recall) replaced(p *pass, from, to int, made []*piece) error {
	r.mu.Lock()
	old := slices.Clone(p.st.pieces[from:to])
	p.st.pieces = slices.Replace(p.st.pieces, from, to, made...)
	r.mu.Unlock()
	err := r.commit(p)
	for _, one := range old {
		one.release()
	}
	return err
}

// rewritten is a document's fields with what has changed of it written in.
func (p *piece) rewritten(n int, has []byte) []byte {
	c, ok := p.changed[n]
	if !ok {
		return has
	}
	out := slices.Clone(has)
	at := 2 * len(digest{})
	order.PutUint32(out[at:], bits32(c.session))
	order.PutUint32(out[at+12:], bits32(c.held))
	return out
}

// joins is how every dictionary of a segment is merged.
func joins() map[string]segment.Join {
	all := search.Joins()
	all[pathsName] = joinPaths
	return all
}

// yield waits while searches run, rests while the machine is pressed for
// memory and waits while that is critical, all within the merge's
// patience. It ends the merge when ctx does, or when patience ends with
// memory still critical.
func (r *Recall) yield(ctx context.Context, w *waiting) func() error {
	return func() error {
		before := w.waited
		defer func() {
			if w.waited > before {
				w.pauses++
			}
		}()
		if r.short() >= pressed {
			w.rest(eased)
		}
		for r.short() >= critical && ctx.Err() == nil {
			if !w.rest(yieldAt) {
				return errShort
			}
		}
		r.giveWay(w)
		return ctx.Err()
	}
}

// giveWay waits while searches run.
func (r *Recall) giveWay(w *waiting) {
	for spent := time.Duration(0); spent < yieldAt &&
		r.searching.Load() > 0 && w.rest(time.Millisecond); {
		spent += time.Millisecond
	}
}

// recheck takes the index up from disk again after a fault, which may have
// left what is in memory half changed. Every segment is read through,
// and one that fails is left to be read again from the store.
func (r *Recall) recheck(ctx context.Context) error {
	st, seq, err := r.load(ctx, manifestName)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		st, seq = newState(0), r.seq
	}
	if err := st.verify(ctx); err != nil {
		st.retire()
		return err
	}
	r.seq = seq
	r.publish(st)
	r.suspect.Store(false)
	return nil
}

// repair reads again the events of segments that could not be used.
func (r *Recall) repair(ctx context.Context, p *pass) error {
	st := p.st
	for len(st.holes) > 0 {
		if err := r.flush(ctx, p); err != nil {
			return err
		}
		if err := r.refill(ctx, p, st.holes[0]); err != nil {
			return err
		}
		r.mu.Lock()
		st.holes = st.holes[1:]
		r.holed.Store(len(st.holes) > 0)
		r.mu.Unlock()
		if err := r.flush(ctx, p); err != nil {
			return err
		}
		measure.Add(ctx, "repaired", 1)
	}
	return nil
}

// refill reads the events of a run of ids into memory again.
func (r *Recall) refill(ctx context.Context, p *pass, of span) error {
	r.mu.Lock()
	p.st.gaps = slices.DeleteFunc(p.st.gaps, func(g gap) bool {
		return g.id >= of.first && g.id <= of.last
	})
	r.mu.Unlock()
	for at := of.first - 1; at < of.last; {
		got, err := r.store.After(ctx, at, r.reads, followed...)
		gone, err := lost(err)
		if err != nil || len(got)+len(gone) == 0 {
			return err
		}
		got = slices.DeleteFunc(got, func(s store.Stored) bool {
			at = max(at, s.ID)
			return s.ID > of.last
		})
		for _, id := range gone {
			at = max(at, id)
		}
		r.add(p.st, got)
		if r.full(p.st) {
			if err := r.flush(ctx, p); err != nil {
				return err
			}
		}
	}
	return nil
}
