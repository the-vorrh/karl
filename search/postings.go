package search

import (
	"encoding/binary"
	"math"

	"github.com/the-vorrh/karl/search/segment"
)

// gone is the new number of a document that a rebuild drops.
const gone = math.MaxUint32

// postings lists the documents holding a term, in order of number. Each
// entry is the gap from the last number, shifted up one bit that says the
// term occurs once, then the count if not, then the occurrences.
//
// An occurrence is the gap from the last position, shifted up one bit
// that says it is wider than a word, then the width if so. A common word
// in a short document costs two or three bytes.
type postings struct {
	// buf holds the entries. It is only ever appended to or replaced, so
	// a slice of it taken under the lock stays good after it.
	buf []byte
	// last is the number of the last document listed.
	last uint32
	// docs counts the entries, dead ones included.
	docs uint32
}

// add appends the entry of a document from the places the term sits.
func (p *postings) add(number uint32, found []occurrence) {
	var scratch [32]byte
	raw, _ := encoded(scratch[:0], 0, found)
	p.put(number, uint64(len(found)), raw)
}

// encoded appends the places a term sits to those before, the last of
// which was at last, and gives the last now.
func encoded(
	raw []byte, last uint32, found []occurrence,
) ([]byte, uint32) {
	for _, o := range found {
		gapped := uint64(o.at-last) << 1
		last = o.at
		if o.width == 1 {
			raw = binary.AppendUvarint(raw, gapped)
			continue
		}
		raw = binary.AppendUvarint(raw, gapped|1)
		raw = binary.AppendUvarint(raw, uint64(o.width))
	}
	return raw, last
}

// put appends an entry whose occurrences are already encoded.
func (p *postings) put(number uint32, count uint64, raw []byte) {
	head := uint64(number-p.last) << 1
	if count == 1 {
		p.buf = binary.AppendUvarint(p.buf, head|1)
	} else {
		p.buf = binary.AppendUvarint(p.buf, head)
		p.buf = binary.AppendUvarint(p.buf, count)
	}
	p.buf = append(p.buf, raw...)
	p.last = number
	p.docs++
}

// renumbered copies the list under new numbers, leaving out the gone.
func (p *postings) renumbered(renumber []uint32) postings {
	var kept postings
	for c := (cursor{rest: p.buf}); c.next(); {
		if number := renumber[c.doc]; number != gone {
			kept.put(number, c.count, c.raw)
		}
	}
	return kept
}

// cursor walks a list one entry at a time.
type cursor struct {
	// rest is what has not been read.
	rest []byte
	// doc is the current entry's document.
	doc uint64
	// gap is how far doc moved to get there.
	gap uint64
	// count is how often the term occurs there.
	count uint64
	// raw holds the occurrences, still encoded.
	raw []byte
	// bad says the list could not be read.
	bad bool
}

// next moves to the following entry, and reports whether there is one.
func (c *cursor) next() bool {
	if len(c.rest) == 0 {
		return false
	}
	head, ok := c.uvarint()
	c.count = 1
	if ok && head&1 == 0 {
		c.count, ok = c.uvarint()
	}
	size := occurrenceBytes(c.rest, c.count)
	// A term that is there no times at all is damage too.
	if !ok || size <= 0 {
		c.bad, c.rest = true, nil
		return false
	}
	c.gap = head >> 1
	c.doc += c.gap
	c.raw, c.rest = c.rest[:size], c.rest[size:]
	return true
}

// whole refuses a list that a walk could not read to its end, so that no
// answer is quietly short of what the list holds.
func (c *cursor) whole() {
	if c.bad {
		panic(segment.ErrDamaged)
	}
}

// uvarint reads one number from the front of the list.
func (c *cursor) uvarint() (uint64, bool) {
	v, n := binary.Uvarint(c.rest)
	if n <= 0 {
		return 0, false
	}
	c.rest = c.rest[n:]
	return v, true
}

// occurrenceBytes measures count occurrences at the front of b, or gives
// a negative number if b does not hold them.
func occurrenceBytes(b []byte, count uint64) int {
	at := 0
	for range count {
		v, n := binary.Uvarint(b[at:])
		if n <= 0 {
			return -1
		}
		at += n
		if v&1 == 0 {
			continue
		}
		if _, n = binary.Uvarint(b[at:]); n <= 0 {
			return -1
		}
		at += n
	}
	return at
}

// span is an occurrence decoded: the words from start up to end.
type span struct {
	// start is the first position covered.
	start uint64
	// end is the position after the last.
	end uint64
}

// appendSpans decodes occurrences that a cursor has already measured,
// adding them to found.
func appendSpans(found []span, raw []byte) []span {
	var at uint64
	for len(raw) > 0 {
		v, n := binary.Uvarint(raw)
		raw = raw[n:]
		width := uint64(1)
		if v&1 == 1 {
			width, n = binary.Uvarint(raw)
			raw = raw[n:]
		}
		at += v >> 1
		found = append(found, span{at, at + width})
	}
	return found
}
