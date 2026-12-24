package recall

import (
	"encoding/binary"
	"math"
)

// reader reads what a manifest keeps. It remembers that it failed, so that
// a caller need ask only once.
type reader struct {
	rest []byte
	bad  bool
}

// number reads an unsigned number.
func (r *reader) number() uint64 {
	v, n := binary.Uvarint(r.rest)
	if n <= 0 {
		r.bad, r.rest = true, nil
		return 0
	}
	r.rest = r.rest[n:]
	return v
}

// id reads an event's id, or a place or time, which are numbers too.
func (r *reader) id() int64 { return signed64(r.number()) }

// index reads a number that points among count things. One that points
// past them is damage, and is not cut down to one that does not.
func (r *reader) index(count int) int32 {
	n := r.number()
	if n > math.MaxInt32 || count < 0 || n >= uint64(count) {
		r.bad = true
		return 0
	}
	return int32(n)
}

// below is index for what is numbered in 32 bits without a sign.
func (r *reader) below(count int) uint32 {
	n := r.number()
	if n > math.MaxUint32 || count < 0 || n >= uint64(count) {
		r.bad = true
		return 0
	}
	return uint32(n)
}

// word reads a number that fits 32 bits.
func (r *reader) word() uint32 {
	n := r.number()
	if n > math.MaxUint32 {
		r.bad = true
		return 0
	}
	return uint32(n)
}

// count reads how many of something follow. Each takes a byte at least, so
// a damaged count cannot claim more than there is.
func (r *reader) count() int {
	n := r.number()
	if n > math.MaxInt32 || n > uint64(len(r.rest)) {
		r.bad, r.rest = true, nil
		return 0
	}
	return int(n)
}

// bytes reads so many bytes.
func (r *reader) bytes(n int) []byte {
	if n < 0 || n > len(r.rest) {
		r.bad, r.rest = true, nil
		return nil
	}
	b := r.rest[:n]
	r.rest = r.rest[n:]
	return b
}

// text reads a string.
func (r *reader) text() string { return string(r.bytes(r.count())) }

// texts reads a list of strings.
func (r *reader) texts() []string {
	var all []string
	for range r.count() {
		all = append(all, r.text())
	}
	return all
}

// numbered reads strings and gives them the numbers they had.
func numbered(r *reader) numbering {
	var t numbering
	for _, s := range r.texts() {
		t.number(s)
	}
	return t
}

// appendText appends a string as text reads it.
func appendText(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

// appendTexts appends a list of strings as texts reads it.
func appendTexts(b []byte, all []string) []byte {
	b = binary.AppendUvarint(b, uint64(len(all)))
	for _, s := range all {
		b = appendText(b, s)
	}
	return b
}

// appendNumbers appends numbers.
func appendNumbers(b []byte, all ...int64) []byte {
	for _, n := range all {
		b = binary.AppendUvarint(b, bits64(n))
	}
	return b
}
