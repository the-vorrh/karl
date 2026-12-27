package search

// A question is walked more than once, and the index in memory may be added
// to meanwhile. Held takes what one query can walk of it, as it stands, so
// that no lock is kept for the walks and each of them sees the same.
//
// Little is copied. A list is only ever appended to or replaced, and so are
// the documents, but for the marks of those that die, which are copied out.

import "github.com/the-vorrh/karl/search/segment"

// Held is a query and the index in memory as it stood when it was asked. It
// does not change, whatever is done with the index after.
type Held struct {
	text   string
	memory *still
}

// still is the words of an index in memory that a query can walk.
type still struct {
	// count and words are the live documents and their words.
	count int
	words uint64
	// docs are all of them, of which only ids and lengths are read, and
	// dead has a bit for each that had died.
	docs []document
	dead []uint64
	// lists are the postings of the query's words, live counts the
	// documents of each, and stems the other words of its stems.
	lists map[string][]byte
	live  map[string]int
	stems map[string][]string
}

// Hold takes of an index what a query can walk.
func Hold(x *Index, text string) *Held {
	x.mu.RLock()
	defer x.mu.RUnlock()
	h := &Held{text: text}
	n := len(x.docs)
	h.memory = &still{count: len(x.byID), words: x.total,
		docs: x.docs[:n:n], lists: map[string][]byte{},
		live: map[string]int{}, stems: map[string][]string{}}
	h.memory.mark(x)
	q := parse(text)
	for _, term := range q.terms {
		h.memory.keep(x, term)
	}
	for _, want := range q.stems {
		h.memory.stem(x, want.stem)
	}
	return h
}

// mark copies which documents have died.
func (s *still) mark(x *Index) {
	if x.dead() == 0 {
		return
	}
	s.dead = make([]uint64, (len(s.docs)+63)/64)
	for i := range s.docs {
		if s.docs[i].dead {
			s.dead[i/64] |= 1 << (i % 64)
		}
	}
}

// keep takes the list of a word, if it has one.
func (s *still) keep(x *Index, word string) {
	if p := x.terms[word]; p != nil {
		n := len(p.buf)
		s.lists[word], s.live[word] = p.buf[:n:n], x.holding(p)
	}
}

// stem takes the lists a walk of a stem may want: the stem's own, that of
// its mark, and those of its other words.
func (s *still) stem(x *Index, stem string) {
	s.keep(x, stem)
	s.keep(x, stemMark+stem)
	s.stems[stem] = x.forms(nil, stem)
	for _, word := range s.stems[stem] {
		s.keep(x, word)
	}
}

// ID is the id of the document with an internal number, as a match in
// memory is placed by.
func (h *Held) ID(number int) int64 { return h.memory.docs[number].id }

// Each shows visit every match of the held query in the index as it stood,
// and in parts, as Across would find it, part after part and in the order
// of their numbers. The parts' segments must be held while it runs.
func (h *Held) Each(parts []*Part, visit func(*Match)) error {
	r := ranking{q: parse(h.text), each: visit}
	r.seen.r = &r
	r.seen.on = func(i int) bool { return r.has(i, r.seen.number) }
	for _, p := range parts {
		r.parts = append(r.parts, p)
	}
	r.memory, r.parts = h.memory, append(r.parts, h.memory)
	return segment.Guard(func() error {
		r.read()
		return nil
	})
}

// size is the live documents and their words.
func (s *still) size() (int, uint64) { return s.count, s.words }

// entries is the list of a word, dead documents included.
func (s *still) entries(term string) []byte { return s.lists[term] }

// holders counts the live documents of a word.
func (s *still) holders(term string) int { return s.live[term] }

// doc is a document by its internal number.
func (s *still) doc(number uint64) (int64, uint32, bool) {
	d := &s.docs[number]
	dead := number/64 < uint64(len(s.dead)) &&
		s.dead[number/64]&(1<<(number%64)) != 0
	return d.id, d.words, !dead
}

// forms appends the other words of a stem that had a list.
func (s *still) forms(words []string, stem string) []string {
	return append(words, s.stems[stem]...)
}
