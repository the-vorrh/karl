package search

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/the-vorrh/karl/search/segment"
)

// compactAt is the fewest replaced documents worth rebuilding the lists
// for. A rebuild also waits until they outnumber the live ones, so that
// its cost is spread thinly over the replacements that caused it.
const compactAt = 1024

// What a term and a document take beside their bytes: their places in maps
// and lists, and what the allocator rounds up.
const termCost, documentCost = 112, 48

// Index is a searchable set of documents. It is safe for any number of
// goroutines to search while others add.
type Index struct {
	// mu guards everything below.
	mu sync.RWMutex
	// terms holds the postings of each term.
	terms map[string]*postings
	// docs is indexed by internal number, which only grows.
	docs []document
	// byID finds the live internal number of a document.
	byID map[int64]uint32
	// stemmed lists, under each stem, the other words indexed that have
	// it, in order. It only grows.
	stemmed map[string][]string
	// total is the number of words in live documents.
	total uint64
	// held is about how many bytes all this takes in memory.
	held int
	// last is the highest id added, which replacing and removing leave
	// as it is.
	last int64
	// batch is how many places of a text are read before they are
	// gathered, which tests lower.
	batch int
}

// document is what is kept of a document besides its postings.
type document struct {
	// id is the caller's number for it.
	id int64
	// words is its length.
	words uint32
	// dead marks one that has since been replaced.
	dead bool
}

// occurrence is one place a term sits in a document.
type occurrence struct {
	// term is the word or compound.
	term string
	// at is the position of its first word.
	at uint32
	// width is the number of words it covers.
	width uint32
}

// batch is how many places are held, of a long text, before they are
// encoded: a place takes a dozen times as much held as encoded.
const batch = 1 << 15

// New returns an empty index.
func New() *Index {
	x := &Index{batch: batch}
	x.terms = map[string]*postings{}
	x.byID = map[int64]uint32{}
	x.stemmed = map[string][]string{}
	return x
}

// Add indexes text as the document id, replacing any earlier one.
func (x *Index) Add(id int64, text string) {
	// The text is read before the lock, to hold searches up less.
	r := readingOf(text, x.batch)
	x.mu.Lock()
	defer x.mu.Unlock()
	x.retire(id)
	number := segment.Count32(len(x.docs))
	x.hold(document{id: id, words: r.words})
	if r.lists == nil {
		x.enter(number, once(r.found))
	}
	for term, l := range r.lists {
		x.put(term, number, l.count, l.raw)
	}
	x.compactIfStale()
}

// enter lists a document under each term of its places, in order.
func (x *Index) enter(number uint32, found []occurrence) {
	for len(found) > 0 {
		n := of(found)
		var scratch [32]byte
		raw, _ := encoded(scratch[:0], 0, found[:n])
		x.put(found[0].term, number, segment.Unsigned(n), raw)
		found = found[n:]
	}
}

// of counts the places, in order, that are of the first one's term.
func of(found []occurrence) int {
	n := 1
	for n < len(found) && found[n].term == found[0].term {
		n++
	}
	return n
}

// put adds a document's entry to the list of a term.
func (x *Index) put(term string, number uint32, count uint64, raw []byte) {
	p := x.list(term)
	space := cap(p.buf)
	p.put(number, count, raw)
	x.held += cap(p.buf) - space
}

// hold records a live document under the next internal number.
func (x *Index) hold(d document) {
	if len(x.byID) == 0 || d.id > x.last {
		x.last = d.id
	}
	x.byID[d.id] = segment.Count32(len(x.docs))
	x.docs = append(x.docs, d)
	x.held += documentCost
	x.total += uint64(d.words)
}

// Last returns the highest id indexed, or zero when there is none, so
// that a caller can resume from it. A document with no words counts.
func (x *Index) Last() int64 {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.last
}

// Held is about how many bytes the index takes in memory.
func (x *Index) Held() int {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.held
}

// listed is where one term sits in a text, encoded.
type listed struct {
	count uint64
	last  uint32
	raw   []byte
}

// reading is what a text has given so far.
type reading struct {
	// found are the terms and where they are, those not yet gathered.
	found []occurrence
	// most is how many are held before they are gathered into lists, or
	// none to hold them all.
	most  int
	lists map[string]*listed
	// at is the next position, counting every word.
	at uint32
	// words counts every word, stop words too, which is the length.
	words uint32
}

// readingOf reads a text, gathering its places when there are most of them. A
// short text is left as places; a long one is all in lists.
func readingOf(text string, most int) reading {
	r := reading{most: most}
	scan(text, r.take)
	if r.lists != nil {
		r.gather()
	}
	return r
}

// gather encodes the places held onto the list of each term. It is done
// only between runs, whose places do not pass one another.
func (r *reading) gather() {
	if r.lists == nil {
		r.lists = map[string]*listed{}
	}
	for found := once(r.found); len(found) > 0; {
		n := of(found)
		l := r.lists[found[0].term]
		if l == nil {
			l = &listed{}
			r.lists[found[0].term] = l
		}
		l.raw, l.last = encoded(l.raw, l.last, found[:n])
		l.count += segment.Unsigned(n)
		found = found[n:]
	}
	r.found = r.found[:0]
}

// take adds what one run yields. A stop word is not indexed unless it is
// written as a name, but it takes up its position and counts in the
// length, which is how much was written.
func (r *reading) take(g group) {
	r.words += segment.Count32(len(g.words))
	for i, w := range g.words {
		if !isStop(w) || g.shown {
			r.add(w, i, 1)
		}
	}
	for _, j := range g.joins {
		if !isStop(j.term) || g.shown {
			r.add(j.term, j.from, j.to-j.from)
		}
	}
	r.stemmed(g)
	r.at += segment.Count32(len(g.words))
	if r.most > 0 && len(r.found) >= r.most {
		r.gather()
	}
}

// add notes a term that starts some words into the run.
func (r *reading) add(term string, from, width int) {
	at := r.at + segment.Count32(from)
	wide := segment.Count32(width)
	r.found = append(r.found, occurrence{term, at, wide})
}

// stemmed lays a word's stem beside it when the two differ. A likely name
// is left alone, and a possessive's stem is already there as a term.
func (r *reading) stemmed(g group) {
	s, ok := g.stem()
	if !ok || g.named || s == g.whole {
		return
	}
	if s != strings.TrimSuffix(g.whole, "'s") {
		r.add(stemMark+s, 0, 1)
	}
}

// once orders occurrences and drops any second one of a term at a place,
// which the splitting rules may offer and a saved list may not hold.
func once(found []occurrence) []occurrence {
	slices.SortFunc(found, func(a, b occurrence) int {
		return cmp.Or(strings.Compare(a.term, b.term),
			cmp.Compare(a.at, b.at), cmp.Compare(a.width, b.width))
	})
	return slices.CompactFunc(found, func(a, b occurrence) bool {
		return a.term == b.term && a.at == b.at
	})
}

// list returns the postings of a term, making them if it is new.
func (x *Index) list(term string) *postings {
	p := x.terms[term]
	if p == nil {
		p = &postings{}
		// A term may be a slice of the text, which must not be kept.
		term = strings.Clone(term)
		x.terms[term] = p
		x.held += len(term) + termCost
		x.learn(term)
	}
	return p
}

// learn files a new term under its stem, so that a search for any word
// of the stem can say which of them a document holds.
func (x *Index) learn(term string) {
	s, differs := stemForm(term)
	if !differs {
		return
	}
	at, known := slices.BinarySearch(x.stemmed[s], term)
	if !known {
		x.stemmed[s] = slices.Insert(x.stemmed[s], at, term)
	}
}

// retire marks the present document of id, if any, as replaced. Its
// postings stay until the next rebuild, and searches pass over them.
func (x *Index) retire(id int64) {
	number, found := x.byID[id]
	if !found {
		return
	}
	x.docs[number].dead = true
	x.total -= uint64(x.docs[number].words)
	delete(x.byID, id)
}

// dead is the number of replaced documents still in the lists.
func (x *Index) dead() int {
	return len(x.docs) - len(x.byID)
}

// compactIfStale rebuilds the lists when most of what they hold is dead.
func (x *Index) compactIfStale() {
	if x.dead() < compactAt || x.dead() <= len(x.byID) {
		return
	}
	docs, renumber := live(x.docs)
	for term, p := range x.terms {
		kept := p.renumbered(renumber)
		if kept.docs == 0 {
			delete(x.terms, term)
			continue
		}
		*p = kept
	}
	x.docs = docs
	for number, d := range docs {
		x.byID[d.id] = uint32(number)
	}
}

// live returns the documents not replaced, and the new number of each old
// one, which is gone for the others.
func live(docs []document) ([]document, []uint32) {
	var kept []document
	renumber := make([]uint32, len(docs))
	for i, d := range docs {
		renumber[i] = gone
		if !d.dead {
			renumber[i] = segment.Count32(len(kept))
			kept = append(kept, d)
		}
	}
	return kept, renumber
}
