package recall

import (
	"errors"
	"maps"
	"math"
	"slices"

	"github.com/the-vorrh/karl/store"
)

// What the manifest keeps beside the names of the segments: how far the
// index has read, what is not a document, who holds what, and what has
// become of the documents since their segments were written.
//
// All of it is
// bounded: the sessions and their sets, the paths' directories, the places
// not read, and the changes, which a merge writes into its segment.

// keptVersion goes up when what is kept here does, or what is indexed.
const keptVersion = 2

// errUnusable says an index on disk cannot be used, and is to be built
// again.
var errUnusable = errors.New("recall: unusable index")

// span is a run of ids.
type span struct{ first, last int64 }

// encode writes what the manifest keeps of a state whose memory is empty,
// into room for about so many bytes, so that it is not copied as it grows.
func encode(st *state, room int) []byte {
	b := append(make([]byte, 0, room), keptVersion)
	b = appendNumbers(b, st.generation, st.last,
		st.anchor.id)
	b = appendText(b, st.anchor.ref)
	b = appendTexts(b, st.sessions)
	b = st.paths.encode(b)
	b = encodeGaps(b, st.gaps)
	b = appendNumbers(b, int64(len(st.damaged)))
	for _, u := range st.damaged {
		b = appendNumbers(b, u.id, int64(u.held))
	}
	b = st.roster.encode(b)
	orphans := slices.Sorted(maps.Keys(st.orphans))
	b = appendNumbers(b, int64(len(orphans)))
	b = appendNumbers(b, orphans...)
	for _, p := range st.pieces {
		b = p.encode(b)
	}
	return b
}

// encode writes a segment's ids, its dead and what has changed.
func (p *piece) encode(b []byte) []byte {
	var dead []int64
	for n := range p.segment().Len() {
		if p.part.Dead(n) {
			dead = append(dead, int64(n))
		}
	}
	b = appendNumbers(b, p.first, p.last, int64(len(dead)))
	b = appendNumbers(b, dead...)
	changed := slices.Sorted(maps.Keys(p.changed))
	b = appendNumbers(b, int64(len(changed)))
	for _, n := range changed {
		c := p.changed[n]
		b = appendNumbers(b, int64(n), int64(c.held),
			int64(c.session)+1)
	}
	return b
}

// left is what the manifest says of a segment before it is opened.
type left struct {
	span
	dead    []int
	changed map[int]change
}

// decode reads what a manifest of so many segments kept.
func decode(b []byte, segments int) (*state, []left, error) {
	if len(b) == 0 || b[0] != keptVersion {
		return nil, nil, errUnusable
	}
	r := &reader{rest: b[1:]}
	st := newState(r.id())
	st.last, st.anchor.id = r.id(), r.id()
	st.anchor.ref = r.text()
	for _, key := range r.texts() {
		st.number(key)
	}
	st.paths = decodePaths(r, len(st.sessions))
	st.gaps = decodeGaps(r)
	for range r.count() {
		u := unseen{id: r.id(), held: r.index(math.MaxInt32)}
		st.damaged = append(st.damaged, u)
	}
	st.roster = decodeRoster(r)
	for range r.count() {
		st.orphans[r.id()] = true
	}
	var all []left
	for range segments {
		all = append(all, st.decodeLeft(r))
	}
	if r.bad || len(r.rest) > 0 || !st.sound() {
		return nil, nil, errUnusable
	}
	return st, all, nil
}

// decodeLeft reads what is kept of one segment.
func (st *state) decodeLeft(r *reader) left {
	l := left{span: span{r.id(), r.id()}, changed: map[int]change{}}
	for range r.count() {
		l.dead = append(l.dead, int(r.id()))
	}
	for range r.count() {
		n := int(r.id())
		// The session is written one up, so that none is nought.
		l.changed[n] = change{r.index(len(st.roster.sets)),
			r.index(len(st.sessions)+1) - 1}
	}
	return l
}

// sound reports whether what is not a document names sets there are.
func (st *state) sound() bool {
	held := func(set int32) bool {
		return set >= 0 && int(set) < len(st.roster.sets)
	}
	for _, g := range st.gaps {
		if !held(g.held) {
			return false
		}
	}
	for _, u := range st.damaged {
		if !held(u.held) {
			return false
		}
	}
	return true
}

// encode appends what paths keeps for all the index: the tools and
// directories calls number, and where each session has been.
func (p *paths) encode(b []byte) []byte {
	b = appendTexts(appendTexts(b, p.tools.all), p.dirs.all)
	b = appendNumbers(b, int64(len(p.stays)))
	for _, session := range slices.Sorted(maps.Keys(p.stays)) {
		stays := p.stays[session]
		b = appendNumbers(b, int64(session), int64(len(stays)))
		for _, s := range stays {
			b = appendNumbers(b, int64(s.position), int64(s.dir),
				int64(s.id))
		}
	}
	b = appendNumbers(b, int64(len(p.starts)))
	for _, session := range slices.Sorted(maps.Keys(p.starts)) {
		b = appendNumbers(b, int64(session), int64(p.starts[session]))
	}
	return b
}

// decodePaths reads them.
func decodePaths(r *reader, sessions int) *paths {
	p := newPaths()
	p.tools, p.dirs = numbered(r), numbered(r)
	for range r.count() {
		session := r.index(sessions)
		for range r.count() {
			s := stay{r.word(), r.below(len(p.dirs.all)), r.word()}
			p.stays[session] = append(p.stays[session], s)
		}
	}
	for range r.count() {
		session := r.index(sessions)
		p.starts[session] = r.below(len(p.dirs.all))
	}
	return p
}

// encode appends the sessions as they stood, each with what it held, and
// then the sets of them.
func (ro *roster) encode(b []byte) []byte {
	b = appendNumbers(b, int64(len(ro.seats)))
	for _, s := range ro.seats {
		b = appendNumbers(b, s.ID, int64(s.Mark), s.held.last,
			int64(len(s.held.steps)))
		b = append(b, s.held.steps...)
		for _, text := range []string{
			s.Key, s.Platform, s.Native, s.Parent, s.Called} {
			b = appendText(b, text)
		}
	}
	b = appendNumbers(b, int64(len(ro.sets)-1))
	for _, set := range ro.sets[1:] {
		b = appendNumbers(b, int64(len(set)))
		for _, n := range set {
			b = appendNumbers(b, int64(n))
		}
	}
	return b
}

// decodeRoster reads the sessions and their sets.
func decodeRoster(r *reader) *roster {
	ro := newRoster()
	for range r.count() {
		s := store.Standing{ID: r.id(), Mark: r.word()}
		held := idList{last: r.id()}
		held.steps = slices.Clone(r.bytes(r.count()))
		r.bad = r.bad || !held.sound()
		s.Key, s.Platform, s.Native = r.text(), r.text(), r.text()
		s.Parent, s.Called = r.text(), r.text()
		ro.seats[ro.seat(s)].held = held
	}
	for range r.count() {
		var set []int32
		for range r.count() {
			set = append(set, r.index(len(ro.seats)))
		}
		ro.number(set)
	}
	return ro
}
