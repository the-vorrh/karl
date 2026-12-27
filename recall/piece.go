package recall

import (
	"encoding/binary"
	"sync"
	"sync/atomic"

	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/stream"
)

// A piece is one segment in use: its words as search reads them, a note of
// each document in the fields, and the paths its calls name. The file is
// not changed once written. What changes of a document after is kept
// beside it, until the segment is merged.

// The fields of a document: its note, and what a call adds to it.
const (
	noteSize   = 2*len(digest{}) + 4 + 8 + 4 + 2 + 1 + 1
	fieldsSize = noteSize + 8 + 4 + 4 + 1
)

// Marks kept beside who a turn is from: a call that only looks into
// history, and a turn that only asks.
const (
	lookupBit = 0x80
	asksBit   = 0x40
	markBits  = lookupBit | asksBit
)

// order is how numbers are written.
var order = binary.LittleEndian

// change is what has become of a document since its segment was written.
type change struct {
	held, session int32
}

// piece is a segment of the index.
type piece struct {
	// part is replaced when more of its documents die.
	part *search.Part
	// first and last are the ids of its first and last documents.
	first, last int64
	// changed has what has become of documents, by their number.
	changed map[int]change
	// shared says a snapshot may have changed.
	shared atomic.Bool
	// marked are the numbers of the lookups, found when first asked.
	marked func() []int
}

// newPiece reads a segment, which it then holds.
func newPiece(s *segment.Segment) (*piece, error) {
	if s.Width() != fieldsSize || s.Len() == 0 {
		return nil, segment.ErrDamaged
	}
	p := &piece{part: search.NewPart(s), changed: map[int]change{}}
	p.marked = sync.OnceValue(func() (all []int) {
		for i := range s.Len() {
			_, _, fields := s.Doc(i)
			if decodeNote(fields).lookup {
				all = append(all, i)
			}
		}
		return all
	})
	err := segment.Guard(func() error {
		p.first, p.last = s.ID(0), s.ID(s.Len()-1)
		return nil
	})
	return p, err
}

// segment is the piece's file.
func (p *piece) segment() *segment.Segment { return p.part.Segment() }

// release lets the file go.
func (p *piece) release() { p.segment().Release() }

// lookups are the numbers of the documents that are lookups.
func (p *piece) lookups() []int {
	if p.marked == nil {
		return nil
	}
	return p.marked()
}

// size is the file's, in bytes.
func (p *piece) size() int64 { return int64(p.segment().Size()) }

// note is the note of the n-th document, as it stands.
func (p *piece) note(n int) note {
	_, _, fields := p.segment().Doc(n)
	read := decodeNote(fields)
	if c, ok := p.changed[n]; ok {
		read.held, read.session = c.held, c.session
	}
	return read
}

// changeOf is what has become of the n-th document.
func (p *piece) changeOf(n int) change {
	was := p.note(n)
	return change{was.held, was.session}
}

// fields are the fields of a document: its note, and its call if it is one.
func fields(n note, c caller) []byte {
	b := append(append(make([]byte, 0, fieldsSize), n.words[:]...),
		n.ref[:]...)
	b = order.AppendUint32(b, bits32(n.session))
	b = order.AppendUint64(b, bits64(n.at))
	b = order.AppendUint32(b, bits32(n.held))
	b = order.AppendUint16(b, bits16(n.kind))
	by := bits8(int8(n.by))
	if n.lookup {
		by |= lookupBit
	}
	if n.asks {
		by |= asksBit
	}
	b = append(b, bits8(n.role), by)
	b = order.AppendUint64(b, bits64(c.position))
	b = order.AppendUint32(b, c.tool)
	b = order.AppendUint32(b, c.dir)
	moves := byte(0)
	if c.moves {
		moves = 1
	}
	return append(b, moves)
}

// decodeNote reads the note in a document's fields. Nothing of it points
// into them.
func decodeNote(b []byte) note {
	at := 2 * len(digest{})
	return note{
		words:   digest(b),
		ref:     digest(b[len(digest{}):]),
		session: signed32(order.Uint32(b[at:])),
		at:      signed64(order.Uint64(b[at+4:])),
		held:    signed32(order.Uint32(b[at+12:])),
		kind:    signed16(order.Uint16(b[at+16:])),
		role:    signed8(b[at+18]),
		by:      stream.Speaker(signed8(b[at+19] &^ markBits)),
		lookup:  b[at+19]&lookupBit != 0,
		asks:    b[at+19]&asksBit != 0,
	}
}

// decodeCall reads what a call added to a document's fields.
func decodeCall(id int64, b []byte) caller {
	b = b[noteSize:]
	return caller{id: id, position: signed64(order.Uint64(b)),
		tool: order.Uint32(b[8:]), dir: order.Uint32(b[12:]),
		moves: b[16] != 0}
}
