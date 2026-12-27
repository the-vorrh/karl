package search

import (
	"cmp"
	"math"
	"slices"

	"github.com/the-vorrh/karl/search/segment"
)

const (
	// k1 sets how soon repeats of a term stop adding to a score.
	k1 = 1.2
	// b sets how far a long document is marked down, from 0 to 1.
	b = 0.75
)

// Hit is a document a search found.
type Hit struct {
	// ID is the number the document was added under.
	ID int64
	// Score is its BM25 score. Higher is better.
	Score float64
	// Matched lists the query terms found in it, in the order asked, and
	// then the other words of their stems that it holds.
	Matched []string
	// Cover is the share of what the query asks that it has, from 0 to
	// 1, rare things counting for more. It does not order Search.
	Cover float64
	// Part and Number say where Across found it: the n-th part, or
	// InMemory, and the document's number there.
	Part, Number int
	// Has has bit i set when it has the i'th of Asks, as written or by
	// stem.
	Has uint64
}

// ranking is the work of one search.
type ranking struct {
	// parts are what is walked, and part the one being walked, the n-th.
	parts []part
	// memory is the part that is an index in memory, if one is.
	memory part
	part   part
	n      int
	// count is how many documents are live in all of them.
	count int
	// q is what was asked.
	q query
	// streams are the walks, those for the query's terms first.
	streams []stream
	// forms are the walks that only name words, moved for hits alone.
	forms []formWalk
	// plans are the query's asks, ready to be weighed.
	plans []plan
	// mean is the mean length of a live document.
	mean float64
	// limit is the number of hits wanted.
	limit int
	// hits holds the best found so far, and some spare.
	hits []Hit
	// floor is the worst hit worth keeping once there are enough.
	floor *Hit
	// reach and next are scratch for following phrases.
	reach, next []uint64
	// all keeps every match, for a filter to be asked about afterwards.
	all bool
	// found holds every match, when all are kept.
	found []candidate
	// marks holds, for each of those, a bit for each term it matched.
	marks []uint64
	// each is shown every match, in place of keeping hits, and seen is
	// what it is shown.
	each func(*Match)
	seen Match
}

// Search returns the best matches for a query, best first and then by id,
// at most limit of them. A limit under one gives none.
func (x *Index) Search(text string, limit int) []Hit {
	return x.SearchIn(text, limit, nil)
}

// SearchIn is Search among the documents keep accepts, or all of them
// when keep is nil. Scores are reckoned over the whole index, so a filter
// changes which documents are returned and never what they score.
//
// keep is asked from the best match down and no further than the limit
// needs, at most once for an id. No lock is held while it runs, so it may
// be slow and may call any method here, Add included.
//
// The results are those of the index as it was before keep was first
// asked. Filtering needs a small record of every match while it runs.
func (x *Index) SearchIn(
	text string, limit int, keep func(id int64) bool,
) []Hit {
	if limit <= 0 {
		return nil
	}
	r := ranking{parts: []part{x}, memory: x, q: parse(text), limit: limit,
		all: keep != nil}
	r.locked(x)
	if keep == nil {
		return r.hits
	}
	return r.choose(keep)
}

// locked reads, holding the index in memory still if there is one.
func (r *ranking) locked(x *Index) {
	if x != nil {
		x.mu.RLock()
		defer x.mu.RUnlock()
	}
	r.read()
}

// read does all of a search that needs the parts, one after another.
func (r *ranking) read() {
	r.open()
	for n, p := range r.parts {
		r.load(n, p)
		for number, ok := r.lowest(); ok; number, ok = r.lowest() {
			r.visit(number)
		}
	}
	r.trim()
}

// holding counts the live documents in a list, which may be none. Only
// when some have been replaced does that need the list to be read.
func (x *Index) holding(p *postings) int {
	if p == nil {
		return 0
	}
	if x.dead() == 0 {
		return int(p.docs)
	}
	count := 0
	for c := (cursor{rest: p.buf}); c.next(); {
		if !x.docs[c.doc].dead {
			count++
		}
	}
	return count
}

// lowest is the smallest document number any walk is on.
func (r *ranking) lowest() (uint64, bool) {
	low, found := uint64(math.MaxUint64), false
	for i := range r.streams {
		if s := &r.streams[i]; s.live && s.doc <= low {
			low, found = s.doc, true
		}
	}
	return low, found
}

// visit scores one document and moves past it.
func (r *ranking) visit(number uint64) {
	id, words, live := r.part.doc(number)
	if live && r.phrasesIn(number) {
		r.match(id, words, number)
	}
	for i := range r.streams {
		if s := &r.streams[i]; s.live && s.doc == number {
			s.decoded = s.decoded[:0]
			if s.live = s.next(); !s.live {
				s.whole()
			}
		}
	}
}

// match notes a document that answers the query. One found only by the
// walks that score nothing does not.
func (r *ranking) match(id int64, words uint32, number uint64) {
	score := r.score(number, words)
	if score == 0 {
		return
	}
	if r.each != nil {
		r.show(id, score, number)
		return
	}
	if r.all {
		r.gather(id, score, number)
		return
	}
	r.offer(Hit{ID: id, Score: score, Part: r.n,
		Number: segment.IntOf(number)}, number)
}

// on reports whether term i is in the document.
func (r *ranking) on(i int, number uint64) bool {
	return r.streams[i].live && r.streams[i].doc == number
}

// score sums BM25 over the terms in the document.
func (r *ranking) score(number uint64, words uint32) float64 {
	length := 1.0
	if r.mean > 0 {
		length = float64(words) / r.mean
	}
	norm := k1 * (1 - b + b*length)
	total, tf := 0.0, 0.0
	for i := range r.streams {
		s := &r.streams[i]
		if r.on(i, number) {
			tf += float64(s.count)
		}
		if s.also > 0 && r.on(s.also-1, number) {
			tf += float64(r.streams[s.also-1].count)
		}
		if s.closes && tf > 0 {
			total += s.gain * tf * (k1 + 1) / (tf + norm)
		}
		if s.closes {
			tf = 0
		}
	}
	return total
}

// better orders hits by score, then by id so that ties are settled.
func better(a, z Hit) int {
	return cmp.Or(cmp.Compare(z.Score, a.Score), cmp.Compare(a.ID, z.ID))
}

// offer keeps a hit if it could be among the best. What it matched is
// only worked out for those kept.
func (r *ranking) offer(h Hit, number uint64) {
	if r.floor != nil && better(h, *r.floor) > 0 {
		return
	}
	on := func(i int) bool { return r.has(i, number) }
	h.Matched = r.matched(on)
	r.cover(&h, on)
	r.hits = append(r.hits, h)
	// Sorting only when twice over keeps the cost per hit small.
	if len(r.hits)-r.limit >= r.limit {
		r.trim()
	}
}

// trim puts the hits in order and drops those past the limit.
func (r *ranking) trim() {
	slices.SortFunc(r.hits, better)
	if len(r.hits) < r.limit || r.limit == 0 {
		return
	}
	r.hits = r.hits[:r.limit]
	worst := r.hits[r.limit-1]
	r.floor = &worst
}
