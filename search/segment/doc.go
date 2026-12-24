// Package segment keeps a part of an index in a file that is written once
// and then read through a map of it: documents with fields of the caller's,
// and dictionaries of keys in order.
//
// A file is a head, the sections one after another, a table of where each
// is, a CRC-32C of each 16 KB chunk of what comes before the table, and a
// foot: where the table and the sums are, the words of all the documents, a
// CRC-32C from the table to there, and a mark. Numbers are little endian.
//
// The first section is the documents, in order of id: each an id, a length
// and the caller's fields, all of one width. The rest are dictionaries.
//
// A dictionary is its entries in order of key, in blocks. An entry is how
// much of the key before it shares, the rest of its key, and its value. A
// block's first key is whole. Where each block starts follows the last, and
// then how many there are, so that a key is found by halving.
//
// Opening a file reads only its head, its table, its sums and its foot, so
// that a large index costs nothing until it is asked. Each chunk is checked
// against its sum the first time it is read, and every length and place is
// checked against what is there before it is used.
//
// What fails a check, and a map of a file cut after it was opened and read
// past its end, panics. Guard turns that into an error, and every reading
// of a segment is made under it.
//
// A Segment is counted: each reader acquires it and releases it, and the
// map is let go by the last. Nothing from it may be kept after that. What
// Doc and the dictionaries give points into the map.
package segment
