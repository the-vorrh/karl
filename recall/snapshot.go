package recall

// A question is walked more than once, and following goes on meanwhile. So
// the walks are over a snapshot: the state as it stood when the question
// came, taken under the lock in a moment and walked without it. A writer
// never waits for a walk, nor does a question that would wait behind one.
//
// Taking one copies little. What a writer would change in place, it first
// copies, once, if a snapshot may have it: the notes in memory, what has
// changed of a segment, and how the sessions stand. The rest is only added
// to or replaced.

import (
	"maps"
	"slices"

	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/stream"
)

// snapshot is as much of a state as a walk reads, which does not change.
type snapshot struct {
	// pieces are the segments, each held until the snapshot is let go.
	pieces []*piece
	// docs are the notes of the documents in memory, and words what the
	// query can walk of them.
	docs  map[int64]note
	words *search.Held
	// sessions are the keys that notes number, and roster who holds what.
	sessions []string
	roster   *roster
	// damaged counts the events passed over, and rereading says some are
	// being read again.
	damaged   int
	rereading bool
	// last is the highest id read.
	last int64
}

// snapshot takes the state as it stands, for a query, or with none for a
// walk of notes. The state must be held still while it does.
func (st *state) snapshot(query string) *snapshot {
	st.shared.Store(true)
	s := &snapshot{docs: st.docs, roster: st.roster.held(), last: st.last,
		sessions: slices.Clip(st.sessions),
		damaged:  st.skipped(), rereading: len(st.holes) > 0}
	if query != "" {
		s.words = search.Hold(st.index, query)
	}
	for _, p := range st.pieces {
		s.pieces = append(s.pieces, p.hold())
	}
	return s
}

// snapshot takes the state searches use, holding it still only as long as
// that takes.
func (r *Recall) snapshot(query string) *snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cur.snapshot(query)
}

// release lets the segments go.
func (s *snapshot) release() {
	for _, p := range s.pieces {
		p.release()
	}
}

// sieve readies a span, as the sessions stood.
func (s *snapshot) sieve(span stream.Span) *sieve {
	return s.roster.sieve(span)
}

// hold is the piece as it stands, its file held until released.
func (p *piece) hold() *piece {
	p.segment().Acquire()
	p.shared.Store(true)
	return &piece{part: p.part, first: p.first, last: p.last,
		marked: p.marked, changed: p.changed}
}

// own is the notes in memory, to be written to.
func (st *state) own() map[int64]note {
	if st.shared.Swap(false) {
		st.docs = maps.Clone(st.docs)
	}
	return st.docs
}

// own is what has changed of the piece's documents, to be written to.
func (p *piece) own() map[int]change {
	if p.shared.Swap(false) {
		p.changed = maps.Clone(p.changed)
	}
	return p.changed
}

// held is the roster as a snapshot reads it: the sessions and the sets of
// them. The sets are only added to.
func (ro *roster) held() *roster {
	ro.shared.Store(true)
	return &roster{seats: slices.Clip(ro.seats),
		sets: slices.Clip(ro.sets)}
}
