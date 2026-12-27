package recall

import (
	"cmp"
	"encoding/binary"
	"slices"
	"sync/atomic"

	"github.com/the-vorrh/karl/store"
)

// Who holds what, and how each session stands, are as of the last follow.
//
// Following events cannot keep them: a session can come to hold events long
// stored, or be given a parent or a name, with no new event. So each follow
// reads how all sessions stand, and what those written since hold. The mark
// kept is the one read before, so that a write between is read next time.
//
// An event read says which sessions hold it, and each of them is given it
// then, so that its list is what it was last seen to hold.

// seat is a session as it stood when last read.
type seat struct {
	store.Standing
	// held are the events it holds, of those read and those not yet.
	held idList
}

// step is a seat joining or leaving a set of holders.
type step struct {
	set, seat int32
	joins     bool
}

// roster is the sessions and the sets of them that hold events. Most events
// have one holder, and those a fork shares have the same few, so each event
// keeps the number of a set.
type roster struct {
	seats []seat
	bySid map[int64]int32
	byKey map[string]int32
	// sets are the distinct sets of seats, each in order. The first is
	// empty.
	sets    [][]int32
	numbers map[string]int32
	// steps are the sets already worked out from others.
	steps map[step]int32
	// shared says a snapshot may have seats.
	shared atomic.Bool
}

// newRoster has no sessions.
func newRoster() *roster {
	return &roster{bySid: map[int64]int32{}, byKey: map[string]int32{},
		sets: [][]int32{nil}, numbers: map[string]int32{"": 0},
		steps: map[step]int32{}}
}

// next is the set that a seat joining or leaving a set makes.
func (ro *roster) next(set, seat int32, joins bool) int32 {
	k := step{set, seat, joins}
	if to, ok := ro.steps[k]; ok {
		return to
	}
	members := slices.Clone(ro.sets[set])
	at, has := slices.BinarySearch(members, seat)
	switch {
	case joins && !has:
		members = slices.Insert(members, at, seat)
	case !joins && has:
		members = slices.Delete(members, at, at+1)
	}
	to := ro.number(members)
	ro.steps[k] = to
	return to
}

// number gives a set its number.
func (ro *roster) number(members []int32) int32 {
	var key []byte
	for _, m := range members {
		key = binary.LittleEndian.AppendUint32(key, bits32(m))
	}
	n, ok := ro.numbers[string(key)]
	if !ok {
		n = int32Of(len(ro.sets))
		ro.sets = append(ro.sets, members)
		ro.numbers[string(key)] = n
	}
	return n
}

// stale reports whether the store numbers its sessions otherwise than when
// they were read, as one made again does: a number is gone, or is another
// session's. Then all of it is read again.
func (ro *roster) stale(now []store.Standing) bool {
	keys := make(map[int64]string, len(now))
	for _, s := range now {
		keys[s.ID] = s.Key
	}
	return slices.ContainsFunc(ro.seats, func(s seat) bool {
		return keys[s.ID] != s.Key
	})
}

// written are the sessions whose rows have been written since they were
// read, lowest first. Marks are compared only for equality.
func (ro *roster) written(now []store.Standing) []int64 {
	var sids []int64
	for _, s := range now {
		n, known := ro.bySid[s.ID]
		if !known || ro.seats[n].Mark != s.Mark {
			sids = append(sids, s.ID)
		}
	}
	slices.Sort(sids)
	return sids
}

// seat gives a session its place in the roster, as it stands now.
func (ro *roster) seat(s store.Standing) int32 {
	n, ok := ro.bySid[s.ID]
	if !ok {
		n = int32Of(len(ro.seats))
		ro.seats = append(ro.seats, seat{})
		ro.bySid[s.ID] = n
	}
	if ro.shared.Swap(false) {
		ro.seats = slices.Clone(ro.seats)
	}
	ro.seats[n].Standing = s
	ro.byKey[s.Key] = n
	return n
}

// meet seats the sessions not yet known, so that events read can be given
// to them. Each keeps a mark it does not have, so that it is read.
func (ro *roster) meet(now []store.Standing) {
	for _, s := range now {
		if _, known := ro.bySid[s.ID]; !known {
			s.Mark = ^s.Mark
			ro.seat(s)
		}
	}
}

// join gives an event to the sessions said to hold it, and gives the number
// of their set. One not yet met is given it when what it holds is read.
func (st *state) join(id int64, held []store.Held) int32 {
	set := int32(0)
	for _, h := range held {
		if n, ok := st.roster.byKey[h.Session.Key]; ok {
			set = st.roster.next(set, n, true)
			st.roster.seats[n].held.add(id)
		}
	}
	return set
}

// seated takes how the written sessions stand and what they now hold.
func (st *state) seated(
	now []store.Standing, written []int64, held map[int64][]int64,
) {
	for _, s := range now {
		if _, again := slices.BinarySearch(written, s.ID); !again {
			continue
		}
		n := st.roster.seat(s)
		st.paths.forget(st.number(s.Key), held[s.ID])
		holds := slices.DeleteFunc(held[s.ID], func(id int64) bool {
			return !st.kept(id)
		})
		st.changed(n, st.roster.seats[n].held.all(), holds)
		st.roster.seats[n].held = listed(holds)
	}
}

// kept reports whether an event is one the index has something of, or may
// yet read.
func (st *state) kept(id int64) bool {
	if id > st.last {
		return true
	}
	if _, ok := st.lookup(id); ok {
		return true
	}
	_, gapped := located(st.gaps, id)
	_, spoilt := located(st.damaged, id)
	return gapped || spoilt
}

// eventID is what has an event's id.
func (u unseen) eventID() int64 { return u.id }

// located finds the one of an event in a list ordered by id.
func located[T interface{ eventID() int64 }](all []T, id int64) (int, bool) {
	return slices.BinarySearchFunc(all, id,
		func(t T, id int64) int { return cmp.Compare(t.eventID(), id) })
}

// changed moves a seat out of the events it no longer holds and into those
// it now does. Both lists are lowest first.
func (st *state) changed(n int32, was, now []int64) {
	for len(was) > 0 || len(now) > 0 {
		switch {
		case len(now) == 0 || len(was) > 0 && was[0] < now[0]:
			st.move(was[0], n, false)
			was = was[1:]
		case len(was) == 0 || now[0] < was[0]:
			st.move(now[0], n, true)
			now = now[1:]
		default:
			was, now = was[1:], now[1:]
		}
	}
}

// move has a seat join or leave the holders of an event read. One not yet
// read says who holds it when it is.
func (st *state) move(id int64, n int32, joins bool) {
	if id > st.last {
		return
	}
	next := func(set int32) int32 {
		return st.roster.next(set, n, joins)
	}
	if i, ok := located(st.gaps, id); ok {
		st.gaps[i].held = next(st.gaps[i].held)
		st.orphan(id, st.gaps[i].held)
		return
	}
	if i, ok := located(st.damaged, id); ok {
		st.damaged[i].held = next(st.damaged[i].held)
		st.orphan(id, st.damaged[i].held)
		return
	}
	was, ok := st.lookup(id)
	if !ok {
		return
	}
	set := next(was.held)
	if set == was.held {
		return
	}
	st.hold(id, set)
	// An event stays where it is counted until that session lets it go,
	// whoever else comes to hold it.
	if !joins && was.session >= 0 &&
		st.sessions[was.session] == st.roster.seats[n].Key {
		st.moved[id] = true
	}
}

// hold notes the set that holds a document.
func (st *state) hold(id int64, set int32) {
	st.orphan(id, set)
	if n, ok := st.docs[id]; ok {
		n.held = set
		st.own()[id] = n
		return
	}
	if p, at, ok := st.within(id); ok {
		c := p.changeOf(at)
		c.held = set
		p.own()[at] = c
	}
}

// rehome notes the session a document is counted in, which changes when its
// holders do.
func (st *state) rehome(id int64, session int32) {
	if n, ok := st.docs[id]; ok {
		n.session = session
		st.own()[id] = n
		return
	}
	if p, at, ok := st.within(id); ok {
		c := p.changeOf(at)
		c.session = session
		p.own()[at] = c
	}
}
