// Package recall finds words within a span. It keeps a search index of the
// store in a folder, follows the store to keep it current, and answers with
// snippets of the best moments rather than everything that matched.
//
// Calls are indexed, and the words of turns of every kind but the harness's,
// meta, a tool's result and a preserved copy. Thinking is never indexed.
// Results and all else are not either: they are most of the bytes, and are
// reached by their time or by their call.
//
// Find follows written rules and calls no model. The matches are what
// search finds for the query, kept if the span takes them, which is judged
// from the index. An empty query gives the newest of the span instead,
// from the store.
//
// An answer is as of the last Follow, for who holds an event and what the
// holders are called as much as for the events. Of the store it needs
// only the lines it shows.
//
// An event belongs to one session: of those holding it, one that was
// neither forked nor started by another, and of those the first by key.
// Nothing in an answer depends on which source was read first.
//
// Matches are ranked by how much of the question they have: the share of
// the things asked, each counted by how rare it is, a stem a little less
// than the word. So a line with the telling word beats a better scorer.
//
// Matches that have the same share go by score, and of those that tie the
// newer comes first and the undated last. Which of two lines still holds is
// for the reader to say, from their dates.
//
// Matches of one session no more than MomentGap apart, each from the next,
// are one moment, shown by its best ranked match, and ranked by it. A
// match with no time is a moment of its own.
//
// Moments whose best matches say exactly the same, for the same tool, are
// given once. The line names other copies, up to a few, and counts more.
//
// An answer says what is missing: what each line lacks of the question,
// what no match in the span has at all, and whether any had everything.
// A question with words no line says will always lack them, so lacking is
// to be read word by word and not as there being no answer.
//
// A question is answered from the index as it was when asked, which
// following goes on changing without waiting for the answer.
//
// What the store says is damaged is passed over and counted, and an answer
// says how much, since it may be missing something.
//
// The index is a folder. The newest documents are in memory, and the rest
// in segments: files written once and read through a map of them, so that
// memory hardly grows with what was followed. A manifest names them, and
// keeps how far the index has read, who holds what and what has changed.
//
// A segment is written and synced before the manifest names it, and the
// manifest is renamed into place, so what is on disk is always whole. What
// cannot be used is read again from the store.
//
// What was followed is written when the memory is full, then when enough
// has changed or time has passed, and on Close. After a crash, following
// takes up from what was last written.
//
// Segments of a size are merged, and one much changed is written again,
// while searches go on: a segment is let go by its last reader.
//
// Processes may share the path. Whoever holds the lock while following is
// the one that writes. The others read what it wrote and catch up from
// there in memory, so their answers are as fresh as its own.
package recall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// Store is what recall needs of a store, which *store.Store has.
type Store interface {
	After(ctx context.Context, id int64, limit int, kinds ...stream.Kind) (
		[]store.Stored, error)
	Generation(ctx context.Context) (int64, error)
	Get(ctx context.Context, ids []int64) ([]store.Stored, error)
	// Standing and Holdings are who holds what, which following events
	// cannot say.
	Standing(ctx context.Context) ([]store.Standing, error)
	Holdings(ctx context.Context, sessions []int64) (
		map[int64][]int64, error)
	Latest(ctx context.Context, span stream.Span, limit int) (
		[]store.Stored, store.Tally, error)
}

const (
	// flushBytes is about how much the newest documents may take in
	// memory before they are written to a segment.
	flushBytes = 12 << 20
	// saveFew is how much must change before a follow writes at once, and
	// saveAfter how long a lesser change waits.
	saveFew   = 5_000
	saveAfter = 5 * time.Minute
)

// Recall is an index of one store. It is safe for concurrent use.
type Recall struct {
	store Store
	path  string
	// flushBytes, few, stale and policy are the sizes things are done
	// at, which tests lower.
	flushBytes, few, stale int
	// turns has a place for each question that may walk at once.
	turns chan struct{}
	// reads is how many events one read of the store asks for.
	reads  int
	policy segment.Policy
	// syncer puts a file on the disk, which tests may leave to the
	// system.
	syncer segment.Syncer
	// sources are the folders, besides the usual ones, that a call may only
	// read and be a lookup.
	sources []string
	// short says how short of memory the machine is.
	short func() int
	// patience is how long a merge may wait in all.
	patience time.Duration
	// free reads the free disk, of which minFree is to be left.
	free    func() (uint64, error)
	minFree uint64
	// now is the clock, and savedAt when the manifest was last written.
	now     func() time.Time
	savedAt time.Time
	// seq counts the manifests, stamped is the last one read or written,
	// kept the bytes of its state, and made counts the segments.
	seq     uint64
	stamped stamp
	kept    int
	made    atomic.Uint64
	// again says that the next pass reads the store from the start.
	again bool
	// walking is called when a walk has its snapshot, and again after the
	// first walk of matches, for tests to change the state there.
	walking func()
	// following lets one Follow run at a time.
	following sync.Mutex
	// bytes is the size of the index and segments how many it is in.
	// tidied says leftovers have been removed, searching counts the
	// searches running, suspect says one met a fault, and holed that
	// the current state has ids still to be read again.
	bytes, segments atomic.Int64
	tidied          bool
	searching       atomic.Int32
	suspect, holed  atomic.Bool
	// mu guards cur, and what changes of any state. It is not held while
	// matches are walked.
	mu sync.RWMutex
	// cur is what searches use.
	cur *state
}

// Option sets something of a Recall.
type Option func(*Recall)

// Clock has time read from now, rather than the system's clock.
func Clock(now func() time.Time) Option {
	return func(r *Recall) { r.now = now }
}

// Disk has merging stop short of leaving less than least bytes free, as
// free reads them.
func Disk(free func() (uint64, error), least uint64) Option {
	return func(r *Recall) { r.free, r.minFree = free, least }
}

// Open reads the index kept at path, or starts an empty one, stopping when
// ctx ends. Segments are checked as they are read. It does not read the
// store: Follow does that. Close keeps what was followed.
func Open(
	ctx context.Context, s Store, path string, opts ...Option,
) (r *Recall, err error) {
	ctx, m := measure.Begin(ctx, "recall.open")
	defer m.End(&err)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	r = &Recall{store: s, path: path, now: time.Now, syncer: segment.Sync,
		flushBytes: flushBytes, few: saveFew, short: memoryShort,
		patience: patience,
		stale:    stale, reads: batchSize,
		policy: segment.Policy{Fan: fan, Unit: unit, Cap: mostBytes},
		turns:  make(chan struct{}, walkers), cur: newState(0),
		walking: func() {}}
	for _, set := range opts {
		set(r)
	}
	if err := r.begin(ctx); err != nil {
		return nil, err
	}
	r.savedAt = r.now()
	return r, nil
}

// begin takes up the index on disk, if there is one that can be used.
func (r *Recall) begin(ctx context.Context) error {
	// Without the lock it is read and not written, and Follow says why.
	release, writer, err := lock(r.path + ".lock")
	if err == nil {
		defer release()
	}
	if writer {
		if err := r.folder(); err != nil {
			return err
		}
	}
	r.unused()
	st, seq, err := r.load(ctx, manifestName)
	if err != nil {
		// Anything unusable is built again, since the store has it
		// all.
		return ctx.Err()
	}
	r.cur, r.seq, r.stamped = st, seq, r.stamp()
	r.holed.Store(len(st.holes) > 0)
	r.measured(st)
	return nil
}

// current is the state searches use now.
func (r *Recall) current() *state {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cur
}

// publish makes st the state searches use, and lets the one it replaces go.
func (r *Recall) publish(st *state) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cur != st {
		r.cur.retire()
		r.cur = st
	}
	r.holed.Store(len(st.holes) > 0)
}

// Rereading says whether part of the index is being read again from the
// store, so that answers may be missing what it held. It may be asked at
// any time, and costs nothing.
func (r *Recall) Rereading() bool { return r.holed.Load() }

// due reports whether it is time to write the index: none of it is written,
// much has changed, or something has and it has been a while.
func (r *Recall) due(st *state) bool {
	switch {
	case r.seq == 0 || st.unsaved >= max(r.few, st.live()/20):
		return true
	}
	return st.unsaved > 0 && r.now().Sub(r.savedAt) >= saveAfter
}

// keep writes what was read when it is due: a new index once it is whole,
// much that has changed, or something after a while.
func (r *Recall) keep(ctx context.Context, p *pass) error {
	if !p.writer {
		return nil
	}
	if p.name == manifestName {
		if !r.due(p.st) {
			return nil
		}
		return r.flush(ctx, p)
	}
	if err := r.flush(ctx, p); err != nil {
		return err
	}
	p.name = manifestName
	if err := r.commit(p); err != nil {
		return err
	}
	return os.Remove(filepath.Join(r.path, buildName))
}

// Close writes what has been followed and not yet written, unless another
// process has the writing of the index or has got further. Call it once
// Follow will not be called again, and before the store is closed.
func (r *Recall) Close() error {
	r.following.Lock()
	defer r.following.Unlock()
	st := r.current()
	if st.unsaved == 0 || r.suspect.Load() {
		return nil
	}
	release, writer, err := lock(r.path + ".lock")
	if err != nil {
		return fmt.Errorf("recall: close: %w", err)
	}
	defer release()
	m, err := segment.Load(filepath.Join(r.path, manifestName))
	if !writer || err == nil && m.Seq > r.seq {
		return nil
	}
	p := &pass{st: st, writer: true, name: manifestName}
	err = r.folder()
	if err == nil {
		err = r.flush(context.Background(), p)
	}
	if err != nil {
		return fmt.Errorf("recall: close: %w", err)
	}
	return nil
}

// faulted notes a fault met in a segment, so that the next follow checks
// them all, and gives the error back.
func (r *Recall) faulted(err error) error {
	if errors.Is(err, segment.ErrDamaged) {
		r.suspect.Store(true)
	}
	return err
}
