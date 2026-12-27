package recall

import (
	"cmp"
	"context"
	"encoding/hex"
	"math"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// untimed is the time noted for an event that has none.
const untimed = math.MinInt64

// note is what is kept of a document besides its words in the index.
type note struct {
	// words tells exact repeats.
	words digest
	// ref is the store's name for the event, which does not change when the
	// store is filled again in another order.
	ref digest
	// session numbers the one the event belongs to, or is -1.
	session int32
	// at is its time in microseconds, or untimed.
	at int64
	// held numbers the set of sessions holding it.
	held int32
	// kind is which of vulture's events it is, and role whose turn, or
	// noRole for what is no turn.
	kind int16
	role int8
	// by is who a turn is from, as far as the event says.
	by stream.Speaker
	// lookup says a call only looks into history.
	lookup bool
	// asks says a turn only asks.
	asks bool
}

// noRole marks what is no turn, which no span by role takes.
const noRole = -1

// unseen is an event read that is no document: a place not read, or a
// damaged event.
type unseen struct {
	id int64
	// held numbers the set of sessions holding it.
	held int32
}

// state is an index and how far it has read: the newest documents in
// memory, and the rest in segments on the disk.
type state struct {
	// generation is the store's as of the last follow that settled.
	generation int64
	// last is the highest id read, indexed or not.
	last int64
	// damaged are the events passed over as unreadable, by id.
	damaged []unseen
	// index has the words of the documents in memory, and docs their
	// notes.
	index *search.Index
	docs  map[int64]note
	// shared says a snapshot may have docs.
	shared atomic.Bool
	// pieces are the segments, oldest first, and holes the ids of those
	// that could not be used, to be read again.
	holes  []span
	pieces []*piece
	// sessions are the keys that notes number, and numbers finds them.
	sessions []string
	numbers  map[string]int32
	// paths is which calls name which paths.
	paths *paths
	// gaps are the places where something could not be read, by id.
	gaps []gap
	// roster is who holds what, and how each session stands.
	roster *roster
	// anchor is the last event read.
	anchor anchor
	// orphans are what no session was last seen to hold, and moved the
	// documents whose own session has let them go.
	orphans, moved map[int64]bool
	// unsaved counts what has changed since the manifest was written.
	unsaved int
}

// newState is an empty index of a generation.
func newState(generation int64) *state {
	return &state{
		generation: generation,
		index:      search.New(),
		docs:       map[int64]note{},
		numbers:    map[string]int32{},
		paths:      newPaths(),
		roster:     newRoster(),
		orphans:    map[int64]bool{},
		moved:      map[int64]bool{},
	}
}

// noteCost is what one note in memory takes.
const noteCost = 112

// held is about how many bytes what is in memory takes.
func (st *state) held() int {
	return st.index.Held() + noteCost*len(st.docs) + st.paths.held
}

// skipped is how many events were passed over as unreadable.
func (st *state) skipped() int {
	return len(st.damaged)
}

// count is how many documents there are.
func (st *state) live() int {
	n := st.index.Len()
	for _, p := range st.pieces {
		n += p.part.Live()
	}
	return n
}

// lookup finds the note of a document.
func (st *state) lookup(id int64) (note, bool) {
	if n, ok := st.docs[id]; ok {
		return n, true
	}
	if p, at, ok := st.within(id); ok {
		return p.note(at), true
	}
	return note{}, false
}

// within finds the segment that has a document, and its number there.
func (st *state) within(id int64) (*piece, int, bool) {
	i, _ := slices.BinarySearchFunc(st.pieces, id,
		func(p *piece, id int64) int { return cmp.Compare(p.last, id) })
	if i == len(st.pieces) || id < st.pieces[i].first {
		return nil, 0, false
	}
	p := st.pieces[i]
	n, ok := p.part.Segment().Find(id)
	return p, n, ok && !p.part.Dead(n)
}

// note records a document in memory, with the sessions the event says hold
// it.
func (st *state) note(s store.Stored) {
	n := note{words: digestOf(s.Event), session: -1, at: untimed,
		held: st.join(s.ID, s.Held),
		kind: kind16(int32(stream.KindOf(s.Event))), role: noRole}
	if s.Event.HasTurn() {
		n.role = role8(int32(s.Event.GetTurn().GetRole()))
		n.by = stream.Said(s.Event)
		n.asks = onlyAsks(words(s.Event))
	}
	n.ref = refDigest(s.Ref)
	if len(s.Held) > 0 {
		n.session = st.number(home(s.Held))
	}
	if !s.Time.IsZero() {
		n.at = s.Time.UnixMicro()
	}
	st.own()[s.ID] = n
	st.orphan(s.ID, n.held)
}

// orphan notes whether anything holds an event read.
func (st *state) orphan(id int64, set int32) {
	if set == 0 {
		st.orphans[id] = true
		return
	}
	delete(st.orphans, id)
}

// home is the key of the session an event is counted in: of those holding
// it, one that was neither forked nor started by another, and of those the
// first by key. Which source was read first makes no difference.
func home(held []store.Held) string {
	copied := func(h store.Held) int {
		about := h.Session.About
		from, by := about.GetForkedFrom(), about.GetParentSession()
		if from == "" && by == "" {
			return 0
		}
		return 1
	}
	first := slices.MinFunc(held, func(a, z store.Held) int {
		return cmp.Or(copied(a)-copied(z),
			strings.Compare(a.Session.Key, z.Session.Key))
	})
	return first.Session.Key
}

// number gives a session key its number.
func (st *state) number(key string) int32 {
	n, ok := st.numbers[key]
	if !ok {
		n = int32Of(len(st.sessions))
		st.sessions = append(st.sessions, key)
		st.numbers[key] = n
	}
	return n
}

// refDigest is a ref as a note keeps it. One that is not hex leaves zeros,
// which only ties can notice.
func refDigest(ref string) digest {
	var d digest
	_, _ = hex.Decode(d[:], []byte(ref))
	return d
}

// retire lets go of the segments of a state no longer in use.
func (st *state) retire() {
	pieces := st.pieces
	st.pieces = nil
	for _, p := range pieces {
		p.release()
	}
}

// verify reads every segment through, and leaves out those that do not
// check, their ids to be read again.
func (st *state) verify(ctx context.Context) error {
	sound := st.pieces[:0]
	for _, p := range st.pieces {
		err := p.segment().Verify(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			sound = append(sound, p)
			continue
		}
		st.holes = append(st.holes, span{p.first, p.last})
		p.release()
	}
	st.pieces = sound
	return nil
}
