package recall

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store"
)

// anchor is the last event read, to know the store by.
type anchor struct {
	id  int64
	ref string
}

// errStale says what was read is of a store that has been made again.
var errStale = errors.New("recall: the store was made again")

// probes is how many documents are looked for when the last event read is
// gone, to tell a store that removed it from another store.
const probes = 8

// sound reports whether what st has read is still of this store: the events
// read are still what they were, and the sessions are numbered as before.
func (r *Recall) sound(ctx context.Context, st *state) (bool, error) {
	if a := st.anchor; a.id > 0 {
		same, gone, err := r.same(ctx, a.id, a.ref)
		if err == nil && gone {
			same, err = r.removed(ctx, st)
		}
		if err != nil || !same {
			return false, err
		}
	}
	if len(st.roster.seats) == 0 {
		return true, nil
	}
	now, err := r.store.Standing(ctx)
	if err != nil {
		return false, err
	}
	return !st.roster.stale(now), nil
}

// same reports whether an event is still as it was, or is gone. A damaged
// one cannot be told, and passes.
func (r *Recall) same(
	ctx context.Context, id int64, ref string,
) (same, gone bool, err error) {
	got, err := r.store.Get(ctx, []int64{id})
	switch {
	case errors.Is(err, store.ErrNotFound):
		return false, true, nil
	case errors.Is(err, store.ErrDamaged):
		return true, false, nil
	case err != nil:
		return false, false, err
	}
	return got[0].Ref == ref, false, nil
}

// removed reports whether the last event read was removed from the store
// the index was made of: the store has read on past it, and documents from
// about the index are as they were. A store put back from an older copy
// has not, and another store has none of them.
func (r *Recall) removed(ctx context.Context, st *state) (bool, error) {
	later, err := r.store.After(ctx, st.anchor.id, 1)
	gone, err := lost(err)
	if err != nil || len(later)+len(gone) == 0 {
		return false, err
	}
	for _, id := range r.probed(st) {
		n, ok := st.lookup(id)
		if !ok {
			continue
		}
		got, err := r.store.Get(ctx, []int64{id})
		switch {
		case errors.Is(err, store.ErrNotFound) || unread(err):
			continue
		case err != nil:
			return false, err
		}
		return refDigest(got[0].Ref) == n.ref, nil
	}
	return false, nil
}

// probed are some documents: the ends of each segment and the newest in
// memory, newest first.
func (r *Recall) probed(st *state) []int64 {
	var ids []int64
	for _, id := range slices.Backward(slices.Sorted(maps.Keys(st.docs))) {
		if ids = append(ids, id); len(ids) >= probes/2 {
			break
		}
	}
	for _, p := range slices.Backward(st.pieces) {
		if ids = append(ids, p.last, p.first); len(ids) >= probes {
			break
		}
	}
	return ids
}

// sync reads how the sessions stand, and what those hold that have been
// written since. Each mark kept is the one read before the holdings.
func (r *Recall) sync(ctx context.Context, st *state) error {
	defer measure.Stage(ctx, "standing")()
	now, err := r.store.Standing(ctx)
	if err != nil {
		return err
	}
	if st.roster.stale(now) {
		return errStale
	}
	written := st.roster.written(now)
	for some := range slices.Chunk(written, sessionsAtOnce) {
		held, err := r.store.Holdings(ctx, some)
		if err != nil {
			return err
		}
		r.took(st, now, some, held)
	}
	measure.Add(ctx, "sessions", int64(len(written)))
	if err := r.rehome(ctx, st); err != nil {
		return err
	}
	return r.reap(ctx, st)
}

// took takes up what some sessions hold.
func (r *Recall) took(
	st *state, now []store.Standing, some []int64,
	held map[int64][]int64,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st.seated(now, some, held)
	st.unsaved += len(some)
}

// sessionsAtOnce is how many sessions' holdings one read asks for, which
// bounds what a first build holds of them.
const sessionsAtOnce = 200

// rehome works out again which session a document is counted in when that
// one has let it go, from who holds it now.
func (r *Recall) rehome(ctx context.Context, st *state) error {
	var ids []int64
	for id := range st.moved {
		if !st.orphans[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for some := range slices.Chunk(ids, batchSize) {
		got, err := r.store.Get(ctx, some)
		if errors.Is(err, store.ErrNotFound) || unread(err) {
			got, err = r.singly(ctx, some)
		}
		if err != nil {
			return err
		}
		r.homed(st, got)
	}
	clear(st.moved)
	return nil
}

// homed notes the session each of these is counted in.
func (r *Recall) homed(st *state, got []store.Stored) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range got {
		if len(s.Held) > 0 {
			st.rehome(s.ID, st.number(home(s.Held)))
		}
	}
}

// reap removes what no session holds, which the store has removed. A
// session written between the reads of who holds what may hold it, so none
// is removed unless no session has been written since.
func (r *Recall) reap(ctx context.Context, st *state) error {
	if len(st.orphans) == 0 {
		return nil
	}
	now, err := r.store.Standing(ctx)
	if err != nil {
		return err
	}
	if len(st.roster.written(now)) > 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := slices.Sorted(maps.Keys(st.orphans))
	st.bury(ids)
	st.unsaved += len(ids)
	measure.Add(ctx, "removed", int64(len(ids)))
	return nil
}

// bury takes events out of the index for good.
func (st *state) bury(ids []int64) {
	dead := map[*piece][]int{}
	for _, id := range ids {
		if _, ok := st.docs[id]; ok {
			st.index.Remove(id)
			delete(st.own(), id)
		} else if p, n, ok := st.within(id); ok {
			dead[p] = append(dead[p], n)
			delete(p.own(), n)
		} else if i, ok := located(st.gaps, id); ok {
			st.gaps = slices.Delete(st.gaps, i, i+1)
		} else if i, ok := located(st.damaged, id); ok {
			st.damaged = slices.Delete(st.damaged, i, i+1)
		}
	}
	for p, numbers := range dead {
		p.part = p.part.Without(numbers...)
	}
	clear(st.orphans)
}
