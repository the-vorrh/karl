package segment

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
)

const (
	// magic begins a segment, and its version follows.
	magic = "KSEG"
	// version goes up when the layout changes.
	version = 2
	// tail ends a segment.
	tail = "GESK"
	// headSize is the magic, the version and the width of a document's
	// fields.
	headSize = len(magic) + 1 + 2
	// sealSize is the checksum and the mark, and footSize those after
	// the places of the table and the sums and the count of words.
	sealSize = 4 + len(tail)
	footSize = 3*8 + sealSize
	// chunkSize is how much each sum is of.
	chunkSize = 16 << 10
	// blockKeys is how many entries a block of a dictionary holds.
	blockKeys = 64
	// idSize and lenSize are a document's id and length.
	idSize, lenSize = 8, 4
)

// docsName names the section of documents.
const docsName = "docs"

// ErrDamaged says a file is not a sound segment of this version.
var ErrDamaged = errors.New("segment: damaged")

// order is how numbers are written.
var order = binary.LittleEndian

// castagnoli is the polynomial of the checksum, which processors reckon.
var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// section is where a part of a segment lies.
type section struct {
	name       string
	from, size int
}

// encodeTable appends where the sections are.
func encodeTable(b []byte, all []section) []byte {
	// #nosec G115 -- a section for each of the few dictionaries there are
	b = append(b, byte(len(all)))
	for _, s := range all {
		// #nosec G115 -- the names are the code's own, a few letters
		b = append(b, byte(len(s.name)))
		b = append(b, s.name...)
		b = order.AppendUint64(b, Unsigned(s.from))
		b = order.AppendUint64(b, Unsigned(s.size))
	}
	return b
}

// decodeTable reads where the sections are, each of which must lie after
// the head and before end.
func decodeTable(b []byte, end int) (map[string]section, error) {
	if len(b) < 1 {
		return nil, ErrDamaged
	}
	count, b := int(b[0]), b[1:]
	all := make(map[string]section, count)
	for range count {
		if len(b) < 1 || len(b) < 1+int(b[0])+16 {
			return nil, ErrDamaged
		}
		n := int(b[0])
		name := string(b[1 : 1+n])
		b = b[1+n:]
		from, size := order.Uint64(b), order.Uint64(b[8:])
		b = b[16:]
		if from < Unsigned(headSize) || from > Unsigned(end) ||
			size > Unsigned(end)-from {
			return nil, ErrDamaged
		}
		all[name] = section{name, IntOf(from), IntOf(size)}
	}
	return all, nil
}

// chunks is how many sums cover so many bytes.
func chunks(covered int) int { return (covered + chunkSize - 1) / chunkSize }
