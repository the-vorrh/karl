package recall

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

const (
	// batchSize is how many events one read of the store asks for.
	batchSize = 500
	// tries bounds how often Follow starts over while events are being
	// removed under it, so that a busy store cannot hold it for ever.
	tries = 3
)

// pass is one reading of the store into a state.
type pass struct {
	st *state
	// writer says this process writes the index, to the manifest named.
	writer bool
	name   string
}

// Follow catches up with the store. If the store has been made again, a
// new index is built while searches go on using the old.
func (r *Recall) Follow(ctx context.Context) (err error) {
	ctx, m := measure.Begin(ctx, "recall.follow")
	defer m.End(&err)
	r.following.Lock()
	defer r.following.Unlock()
	release, writer, err := lock(r.path + ".lock")
	if err != nil {
		return fmt.Errorf("recall: lock: %w", err)
	}
	defer release()
	// A segment that faults under it fails the follow, and the next
	// reads what is on disk again.
	wrote := r.made.Load()
	err = segment.Guard(func() error { return r.pursue(ctx, writer) })
	// What building and merging took is given back, rather than kept for
	// the next time.
	if r.made.Load() != wrote {
		debug.FreeOSMemory()
	}
	if err != nil {
		return fmt.Errorf("recall: follow: %w", r.faulted(err))
	}
	return nil
}

// pursue brings the index up to the store, and then merges what is due.
func (r *Recall) pursue(ctx context.Context, writer bool) error {
	if writer {
		if err := r.prepare(ctx); err != nil {
			return err
		}
	}
	for try := 1; ; try++ {
		settled, err := r.pass(ctx, writer)
		if err != nil {
			return err
		}
		if settled || try == tries {
			break
		}
	}
	if writer {
		return r.maintain(ctx)
	}
	return nil
}

// prepare gets the writer's index ready: its folder made, what another
// writer wrote since taken up, and what a fault put in doubt checked.
func (r *Recall) prepare(ctx context.Context) error {
	if err := r.folder(); err != nil {
		return err
	}
	if err := r.adopt(ctx); err != nil {
		return err
	}
	if !r.tidied {
		r.tidy()
		r.tidied = true
	}
	if r.suspect.Load() {
		return r.recheck(ctx)
	}
	return nil
}

// pass reads the store to its end once, and then who holds what. It is
// settled if nothing was removed meanwhile.
func (r *Recall) pass(ctx context.Context, writer bool) (bool, error) {
	generation, err := r.store.Generation(ctx)
	if err != nil {
		return false, err
	}
	st, live, err := r.start(ctx)
	if err != nil {
		return false, err
	}
	if live {
		r.publish(st)
	}
	p := &pass{st: st, writer: writer, name: manifestName}
	if !live {
		p.name = buildName
	}
	err = r.bring(ctx, p)
	if errors.Is(err, errStale) {
		r.again = true
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return r.settle(ctx, p, generation)
}

// bring brings a state up to the store: the sessions there now, what is
// missing of it, what is new, and who holds what.
func (r *Recall) bring(ctx context.Context, p *pass) error {
	now, err := r.store.Standing(ctx)
	if err != nil {
		return err
	}
	if p.st.roster.stale(now) {
		return errStale
	}
	r.mu.Lock()
	p.st.roster.meet(now)
	r.mu.Unlock()
	if p.writer {
		if err := r.repair(ctx, p); err != nil {
			return err
		}
	}
	if err := r.catchUp(ctx, p); err != nil {
		return err
	}
	return r.sync(ctx, p.st)
}

// settle publishes what was read, and keeps it.
func (r *Recall) settle(
	ctx context.Context, p *pass, generation int64,
) (bool, error) {
	after, err := r.store.Generation(ctx)
	if err != nil {
		return false, err
	}
	settled := after == generation && len(p.st.orphans) == 0
	if settled && p.st.generation != generation {
		p.st.generation = generation
		p.st.unsaved++
	}
	r.publish(p.st)
	return settled, r.keep(ctx, p)
}

// start picks the state to read on from, and reads from the beginning when
// the store has been made again. It is live if searches may see it while it
// is still being read.
func (r *Recall) start(ctx context.Context) (*state, bool, error) {
	cur := r.current()
	if !r.again {
		sound, err := r.sound(ctx, cur)
		if err != nil || sound {
			return cur, true, err
		}
	}
	r.again = false
	if cur.live() == 0 {
		return newState(0), true, nil
	}
	st, err := r.resumed(ctx)
	return st, false, err
}

// followed are the kinds read: those searched, records, which say what
// directory a session is in, and findings, which say what was not read.
var followed = append(slices.Clone(searched),
	stream.Record, stream.Finding)

// catchUp adds everything after what the state has, writing a segment each
// time the memory is full. Only the kinds followed are asked for, so that
// no block of results is unpacked.
func (r *Recall) catchUp(ctx context.Context, p *pass) error {
	for {
		read, err := r.batch(ctx, p.st)
		if err != nil || read == 0 {
			return err
		}
		if !p.writer || !r.full(p.st) {
			continue
		}
		if err := r.checkpoint(ctx, p); err != nil {
			return err
		}
	}
}

// full reports whether what is in memory is due to be written.
func (r *Recall) full(st *state) bool {
	return st.held() >= r.flushBytes
}

// checkpoint writes what is in memory to a segment, once who holds it is
// known, and merges what that leaves to merge.
func (r *Recall) checkpoint(ctx context.Context, p *pass) error {
	if err := r.sync(ctx, p.st); err != nil {
		return err
	}
	if err := r.flush(ctx, p); err != nil {
		return err
	}
	return r.merges(ctx, p)
}

// batch reads the next events into st, and says how many it got past. Those
// that are damaged are counted and left behind, so that one bad block does
// not stop the index for good.
func (r *Recall) batch(ctx context.Context, st *state) (int, error) {
	done := measure.Stage(ctx, "after")
	got, err := r.store.After(ctx, st.last, r.reads, followed...)
	done()
	gone, err := lost(err)
	if err != nil {
		return 0, err
	}
	done = measure.Stage(ctx, "index")
	r.add(st, got)
	done()
	if len(got) > 0 {
		last := got[len(got)-1]
		st.anchor = anchor{last.ID, last.Ref}
	}
	st.unsaved += len(got) + len(gone)
	measure.Add(ctx, "events", int64(len(got)))
	r.spoilt(st, gone)
	return len(got) + len(gone), nil
}

// spoilt notes events that could not be read.
func (r *Recall) spoilt(st *state, ids []int64) {
	if len(ids) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range slices.Sorted(slices.Values(ids)) {
		if i, known := located(st.damaged, id); !known {
			u := unseen{id: id}
			st.damaged = slices.Insert(st.damaged, i, u)
			st.orphan(id, 0)
		}
		st.last = max(st.last, id)
	}
}

// lost takes the ids of damaged events out of an error from the store. Any
// other error is given back.
func lost(err error) ([]int64, error) {
	var damage *store.Damage
	if errors.As(err, &damage) {
		return damage.IDs, nil
	}
	return nil, err
}

// add indexes a batch. Each event is noted and indexed under one lock, so
// that a question, which holds it off, sees the two agree.
func (r *Recall) add(st *state, got []store.Stored) {
	for _, s := range got {
		text, names := taken(s.Event)
		r.noted(st, s, text, names)
	}
}

// noted notes what is kept of an event besides its words.
func (r *Recall) noted(
	st *state, s store.Stored, text string, names spelling,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Its holders are noted as of one read.
	st.last = max(st.last, s.ID)
	if text != "" {
		st.note(s)
		st.index.Add(s.ID, text)
	}
	st.place(s, names)
	// Where the call was made is known once the event is placed.
	if text != "" && names.looks &&
		names.reads.in(st.folderOf(s, names.dir), r.sources) {
		n := st.own()[s.ID]
		n.lookup = true
		st.own()[s.ID] = n
	}
}
