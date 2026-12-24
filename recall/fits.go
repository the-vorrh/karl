package recall

import "math"

// Numbers are kept narrower than Go counts them, in memory and on disk.
// Every narrowing is here, or in the reader of a manifest, where it is
// checked: none may cut a large number down to one that passes for another.

// int32Of is a count of things held in memory, as a number of one. Memory
// runs out long before there are too many, and one too many says so.
func int32Of(n int) int32 {
	if n < 0 || n > math.MaxInt32 {
		panic(errCrowded)
	}
	return int32(n)
}

// uint32Of is int32Of for what is numbered from nought in 32 bits.
func uint32Of(n int) uint32 {
	if n < 0 || uint64(n) > math.MaxUint32 {
		panic(errCrowded)
	}
	return uint32(n)
}

// held32 is a place in a session, or the last there can be.
func held32(n int64) uint32 {
	if n < 0 || n > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(n)
}

// kind16 is an event's kind as a note keeps it. A kind past what there is
// room for is kept as the last, which no span asks for, and not as another.
func kind16(n int32) int16 {
	if n < math.MinInt16 || n > math.MaxInt16 {
		return math.MaxInt16
	}
	return int16(n)
}

// role8 is a turn's role as a note keeps it, past what there is room for as
// kind16 does.
func role8(n int32) int8 {
	if n < math.MinInt8 || n > math.MaxInt8 {
		return math.MaxInt8
	}
	return int8(n)
}

// Whole numbers written and read back bit for bit, so that a number below
// nought, as -1 for no session is, comes back as it was.

// bits32 writes what signed32 reads.
func bits32(n int32) uint32 {
	return uint32(n) // #nosec G115 -- the same 32 bits, read by signed32
}

// signed32 reads what bits32 wrote.
func signed32(u uint32) int32 {
	return int32(u) // #nosec G115 -- the same 32 bits, written by bits32
}

// bits64 writes what signed64 reads.
func bits64(n int64) uint64 {
	return uint64(n) // #nosec G115 -- the same 64 bits, read by signed64
}

// signed64 reads what bits64 wrote.
func signed64(u uint64) int64 {
	return int64(u) // #nosec G115 -- the same 64 bits, written by bits64
}

// bits16 writes what signed16 reads.
func bits16(n int16) uint16 {
	return uint16(n) // #nosec G115 -- the same 16 bits, read by signed16
}

// signed16 reads what bits16 wrote.
func signed16(u uint16) int16 {
	return int16(u) // #nosec G115 -- the same 16 bits, written by bits16
}

// bits8 writes what signed8 reads.
func bits8(n int8) byte {
	return byte(n) // #nosec G115 -- the same 8 bits, read by signed8
}

// signed8 reads what bits8 wrote.
func signed8(b byte) int8 {
	return int8(b) // #nosec G115 -- the same 8 bits, written by bits8
}

// length is how many there are of something, which is never below nought.
func length(n int) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}
