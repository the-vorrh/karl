package search

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"strings"

	"github.com/the-vorrh/karl/search/segment"
)

// A search walks parts: an index in memory, and segments on disk. What a
// term weighs, and how long a document is beside the others, are reckoned
// over all of them, so how documents are split between parts makes no
// difference to what is found or what it scores.

// InMemory is the Part of a hit found in the index in memory.
const InMemory = -1

// The dictionaries a segment keeps words in.
const (
	// termsName has each term's postings: how many documents, the last
	// one's number, and the entries.
	termsName = "terms"
	// stemsName has, under each stem, the other words of it.
	stemsName = "stems"
)

// part is a body of postings that a search walks.
type part interface {
	// size counts the live documents and their words.
	size() (docs int, words uint64)
	// entries are the postings of a term, or nothing.
	entries(term string) []byte
	// holders counts the live documents in the list of a term.
	holders(term string) int
	// doc is a document by its number in the part, and whether it is
	// live.
	doc(number uint64) (id int64, words uint32, live bool)
	// forms appends the other words of a stem that the part has.
	forms(words []string, stem string) []string
}

// Part is the words of a segment, less those of the documents that are
// dead. It does not change: Without makes another.
type Part struct {
	seg          *segment.Segment
	terms, stems segment.Dict
	// words counts those of the live documents.
	words uint64
	// dead has a bit for each dead document, and gone counts them.
	dead []uint64
	gone int
}

// NewPart reads the words of a segment, all of whose documents are live.
// The segment stays the caller's to hold and let go.
func NewPart(s *segment.Segment) *Part {
	p := &Part{seg: s, terms: s.Dict(termsName), stems: s.Dict(stemsName)}
	p.words = s.Words()
	return p
}

// Segment is where the part's words are.
func (p *Part) Segment() *segment.Segment { return p.seg }

// Live counts the documents not dead.
func (p *Part) Live() int { return p.seg.Len() - p.gone }

// Dead reports whether the n-th document is.
func (p *Part) Dead(n int) bool {
	return n/64 < len(p.dead) && p.dead[n/64]&(1<<(n%64)) != 0
}

// Without is the part with more of its documents dead, by their numbers.
func (p *Part) Without(numbers ...int) *Part {
	less := *p
	less.dead = make([]uint64, (p.seg.Len()+63)/64)
	copy(less.dead, p.dead)
	for _, n := range numbers {
		if less.Dead(n) {
			continue
		}
		_, words, _ := p.seg.Doc(n)
		less.words -= uint64(words)
		less.dead[n/64] |= 1 << (n % 64)
	}
	less.gone = 0
	for _, w := range less.dead {
		less.gone += bits.OnesCount64(w)
	}
	return &less
}

// size is the live documents and their words.
func (p *Part) size() (int, uint64) { return p.Live(), p.words }

// entry is a term's postings: how many documents it lists, the number of
// the last, and the list.
func (p *Part) entry(term string) (docs, last uint64, list []byte) {
	v, ok := p.terms.Get(term)
	if !ok {
		return 0, 0, nil
	}
	return splitEntry(v)
}

// splitEntry reads a term's value. One that cannot be read is damage,
// which segment.Guard makes an error of.
func splitEntry(v []byte) (docs, last uint64, list []byte) {
	docs, n := binary.Uvarint(v)
	if n <= 0 {
		panic(segment.ErrDamaged)
	}
	last, m := binary.Uvarint(v[n:])
	if m <= 0 {
		panic(segment.ErrDamaged)
	}
	return docs, last, v[n+m:]
}

// entries is the list of a term, dead documents included.
func (p *Part) entries(term string) []byte {
	_, _, list := p.entry(term)
	return list
}

// holders reads the list only when some documents are dead.
func (p *Part) holders(term string) int {
	docs, _, list := p.entry(term)
	if p.gone == 0 {
		if docs > segment.Unsigned(p.seg.Len()) {
			panic(fmt.Errorf("%w: a list of %d documents",
				segment.ErrDamaged, docs))
		}
		return segment.IntOf(docs)
	}
	count := 0
	c := cursor{rest: list}
	for c.next() {
		if _, _, live := p.doc(c.doc); live {
			count++
		}
	}
	c.whole()
	return count
}

// doc is the n-th of the segment, which a list may wrongly name.
func (p *Part) doc(number uint64) (int64, uint32, bool) {
	if number >= segment.Unsigned(p.seg.Len()) {
		panic(fmt.Errorf("%w: a list names document %d",
			segment.ErrDamaged, number))
	}
	n := segment.IntOf(number)
	id, words, _ := p.seg.Doc(n)
	return id, words, !p.Dead(n)
}

// forms appends those the segment kept under the stem.
func (p *Part) forms(words []string, stem string) []string {
	v, ok := p.stems.Get(stem)
	if !ok {
		return words
	}
	// The words are copied out, since they outlive the map.
	return append(words, strings.Split(string(v), "\x00")...)
}

// Across searches an index in memory, which may be none, and parts, as one
// index, and gives the best matches, at most limit of them. The parts'
// segments must be held while it runs.
func Across(
	x *Index, parts []*Part, text string, limit int,
) (hits []Hit, err error) {
	if limit <= 0 {
		return nil, nil
	}
	r := ranking{q: parse(text), limit: limit}
	for _, p := range parts {
		r.parts = append(r.parts, p)
	}
	if x != nil {
		r.memory, r.parts = x, append(r.parts, x)
	}
	err = segment.Guard(func() error {
		r.locked(x)
		return nil
	})
	return r.hits, err
}

// The index in memory is a part too. A search holds its lock.

// size is the live documents and their words.
func (x *Index) size() (int, uint64) { return len(x.byID), x.total }

// entries is the list of a term, dead documents included.
func (x *Index) entries(term string) []byte {
	if p := x.terms[term]; p != nil {
		return p.buf
	}
	return nil
}

// holders counts the live documents of a term.
func (x *Index) holders(term string) int { return x.holding(x.terms[term]) }

// doc is a document by its internal number.
func (x *Index) doc(number uint64) (int64, uint32, bool) {
	d := x.docs[number]
	return d.id, d.words, !d.dead
}

// forms appends the words under a stem that have a list.
func (x *Index) forms(words []string, stem string) []string {
	for _, w := range x.stemmed[stem] {
		if x.terms[w] != nil {
			words = append(words, w)
		}
	}
	return words
}
