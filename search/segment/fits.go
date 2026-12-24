package segment

import "math"

// A file's numbers are wider than Go counts with, or of another kind. Every
// conversion between them is here, or checked where it is made.

// IntOf is a number read from a file, as one to count with. One past what
// can be counted with is damage, which Guard makes an error of.
func IntOf(v uint64) int {
	if v > math.MaxInt {
		panic(ErrDamaged)
	}
	return int(v)
}

// Number32 is a document's number, as a list in a file names it. One past
// 32 bits is damage, and is not cut down to another document's.
func Number32(v uint64) uint32 {
	if v > math.MaxUint32 {
		panic(ErrDamaged)
	}
	return uint32(v)
}

// Count32 is a count of what is held or has been written, in 32 bits. There
// is room on no machine for too many.
func Count32(n int) uint32 {
	if n < 0 || uint64(n) > math.MaxUint32 {
		panic(ErrDamaged)
	}
	return uint32(n)
}

// Unsigned is a place in a file, or a length, as it is written. Neither is
// ever below nought.
func Unsigned(n int) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}

// bits64 writes a document's id, which signed64 reads.
func bits64(n int64) uint64 {
	return uint64(n) // #nosec G115 -- the same 64 bits, read by signed64
}

// signed64 reads what bits64 wrote.
func signed64(u uint64) int64 {
	return int64(u) // #nosec G115 -- the same 64 bits, written by bits64
}
