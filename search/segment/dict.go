package segment

import (
	"bytes"
	"encoding/binary"
)

// Dict is a dictionary of a segment: keys in order, each with a value.
type Dict struct {
	s *Segment
	// from is where the entries begin. They end at entries from there,
	// where the starts of the blocks follow, of which there are blocks.
	from, blocks, entries int
}

// newDict reads how many blocks the dictionary of size bytes at from has.
func newDict(s *Segment, from, size int) (Dict, error) {
	if size < 4 {
		return Dict{}, ErrDamaged
	}
	count := uint64(order.Uint32(s.read(from+size-4, from+size)))
	if count > uint64(size-4)/8 {
		return Dict{}, ErrDamaged
	}
	d := Dict{s: s, from: from, blocks: IntOf(count)}
	d.entries = size - 4 - 8*d.blocks
	return d, nil
}

// start is where a block begins.
func (d Dict) start(i int) int {
	at := d.from + d.entries + 8*i
	return IntOf(order.Uint64(d.s.read(at, at+8)))
}

// block is the entries of the i-th block.
func (d Dict) block(i int) []byte {
	start, end := d.start(i), d.entries
	if i+1 < d.blocks {
		end = d.start(i + 1)
	}
	if start < 0 || start > end || end > d.entries {
		panic(ErrDamaged)
	}
	return d.s.read(d.from+start, d.from+end)
}

// Entries walks the entries of a dictionary.
type Entries struct {
	d     Dict
	block int
	rest  []byte
	// again has Next give the entry it is on once more.
	again bool
	// Key and Value are the entry's. Value points into the map, and Key
	// is the walk's own, changed by Next.
	Key, Value []byte
}

// All walks every entry, from the first.
func (d Dict) All() Entries { return Entries{d: d} }

// Next moves to the following entry, and says whether there is one.
func (e *Entries) Next() bool {
	if e.again {
		e.again = false
		return true
	}
	if len(e.rest) == 0 {
		if e.block >= e.d.blocks {
			return false
		}
		e.rest = e.d.block(e.block)
		e.block++
		e.Key = e.Key[:0]
	}
	shared := e.number()
	suffix := e.take(e.number())
	if shared > uint64(len(e.Key)) {
		panic(ErrDamaged)
	}
	e.Key = append(e.Key[:shared], suffix...)
	e.Value = e.take(e.number())
	return true
}

// number reads a number. A dictionary that cannot be read is damaged,
// which Guard makes an error of.
func (e *Entries) number() uint64 {
	v, n := binary.Uvarint(e.rest)
	if n <= 0 {
		panic(ErrDamaged)
	}
	e.rest = e.rest[n:]
	return v
}

// take reads so many bytes.
func (e *Entries) take(n uint64) []byte {
	if n > uint64(len(e.rest)) {
		panic(ErrDamaged)
	}
	b := e.rest[:n:n]
	e.rest = e.rest[n:]
	return b
}

// first is the first key of a block, as it lies in the map.
func (d Dict) first(i int) []byte {
	e := Entries{d: d, rest: d.block(i)}
	e.number()
	return e.take(e.number())
}

// From walks the entries from the first whose key is not before key.
func (d Dict) From(key []byte) Entries {
	low, high := 0, d.blocks
	for low < high {
		mid := int(uint(low+high) >> 1)
		if bytes.Compare(d.first(mid), key) <= 0 {
			low = mid + 1
		} else {
			high = mid
		}
	}
	e := Entries{d: d, block: max(low-1, 0)}
	for e.Next() {
		if bytes.Compare(e.Key, key) >= 0 {
			e.again = true
			break
		}
	}
	return e
}

// Get is the value of a key, which points into the map.
func (d Dict) Get(key string) ([]byte, bool) {
	e := d.From([]byte(key))
	if e.Next() && string(e.Key) == key {
		return e.Value, true
	}
	return nil, false
}
