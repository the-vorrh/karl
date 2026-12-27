package search

import (
	"encoding/binary"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/search/segment"
)

// errOrder says documents were added out of the order of their ids, which
// a segment keeps them in.
var errOrder = errors.New("search: ids out of order")

// Remove takes the document id out of the index, if it is there.
func (x *Index) Remove(id int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.retire(id)
	x.compactIfStale()
}

// Len counts the documents.
func (x *Index) Len() int {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return len(x.byID)
}

// Write puts the index into a segment: a document for each, with the
// fields the caller gives for its id, and then the dictionaries of words.
// The documents must have been added in order of id. The caller may add
// dictionaries of its own after.
func (x *Index) Write(
	w *segment.Writer, fields func(id int64) []byte,
) error {
	x.mu.RLock()
	defer x.mu.RUnlock()
	docs, renumber := live(x.docs)
	for i, d := range docs {
		if i > 0 && d.id <= docs[i-1].id {
			return errOrder
		}
		w.Doc(d.id, d.words, fields(d.id))
	}
	x.writeTerms(w, renumber)
	x.writeStems(w)
	return nil
}

// writeTerms writes each term's postings under the new numbers.
func (x *Index) writeTerms(w *segment.Writer, renumber []uint32) {
	w.Dict(termsName)
	var value []byte
	for _, term := range slices.Sorted(maps.Keys(x.terms)) {
		p := *x.terms[term]
		if x.dead() > 0 {
			p = p.renumbered(renumber)
		}
		if p.docs == 0 {
			continue
		}
		value = appendEntry(value[:0], uint64(p.docs), uint64(p.last),
			p.buf)
		w.Add([]byte(term), value)
	}
}

// appendEntry appends a term's value: how many documents it lists, the
// number of the last, and the list.
func appendEntry(b []byte, docs, last uint64, list []byte) []byte {
	b = binary.AppendUvarint(b, docs)
	b = binary.AppendUvarint(b, last)
	return append(b, list...)
}

// writeStems writes, under each stem, the words of it that have a live
// document.
func (x *Index) writeStems(w *segment.Writer) {
	w.Dict(stemsName)
	for _, stem := range slices.Sorted(maps.Keys(x.stemmed)) {
		var words []string
		for _, word := range x.stemmed[stem] {
			if x.holding(x.terms[word]) > 0 {
				words = append(words, word)
			}
		}
		if len(words) > 0 {
			w.Add([]byte(stem), []byte(strings.Join(words, "\x00")))
		}
	}
}
