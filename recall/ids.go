package recall

import (
	"encoding/binary"
	"math"
	"slices"
)

// idList is a list of ids, lowest first, kept as the steps from one to the
// next, which for what a session holds are mostly a byte each.
type idList struct {
	steps []byte
	last  int64
	// at and id are a place in the list, the id whose step ends at byte at.
	// A session's ids mostly come in order, many of them listed already,
	// so each is looked for from where the one before was, and following a
	// session reads its list once and not once for each of its events.
	at int
	id int64
}

// listed makes a list of ids that are lowest first.
func listed(ids []int64) idList {
	var l idList
	for _, id := range ids {
		l.steps = binary.AppendUvarint(l.steps, bits64(id-l.last))
		l.last = id
	}
	return l
}

// sound reports whether the steps of a list read from disk can be of ids,
// and lead to the last it says.
func (l idList) sound() bool {
	at := int64(0)
	for b := l.steps; len(b) > 0; {
		step, n := binary.Uvarint(b)
		if n <= 0 || step > bits64(math.MaxInt64-at) {
			return false
		}
		at, b = at+signed64(step), b[n:]
	}
	return at == l.last
}

// all are the ids.
func (l idList) all() []int64 {
	var ids []int64
	at := int64(0)
	for b := l.steps; len(b) > 0; {
		step, n := binary.Uvarint(b)
		if n <= 0 {
			break
		}
		at, b = at+signed64(step), b[n:]
		ids = append(ids, at)
	}
	return ids
}

// add puts an id in its place, if it is not there.
func (l *idList) add(id int64) {
	if id > l.last {
		l.steps = binary.AppendUvarint(l.steps, bits64(id-l.last))
		l.last = id
		return
	}
	if id < l.id {
		l.at, l.id = 0, 0
	}
	for l.id < id && l.at < len(l.steps) {
		step, n := binary.Uvarint(l.steps[l.at:])
		if n <= 0 {
			return
		}
		next := l.id + signed64(step)
		if next > id {
			l.insert(id, next, n)
			return
		}
		l.at, l.id = l.at+n, next
	}
}

// insert puts an id between the place and next, whose step there is size
// bytes, and makes it the place.
func (l *idList) insert(id, next int64, size int) {
	var both [2 * binary.MaxVarintLen64]byte
	two := binary.AppendUvarint(both[:0], bits64(id-l.id))
	mine := len(two)
	two = binary.AppendUvarint(two, bits64(next-id))
	l.steps = slices.Replace(l.steps, l.at, l.at+size, two...)
	l.at, l.id = l.at+mine, id
}
