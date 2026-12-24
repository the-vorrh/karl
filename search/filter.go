package search

// A filtered search keeps every match, then asks about them from the best
// down. Only that order lets it ask no more often than it must, and only
// with the matches in hand can it ask without holding the lock.

// candidate is a match waiting to be put to the filter.
type candidate struct {
	// id is the document's.
	id int64
	// score is its BM25 score.
	score float64
	// slot finds its bits in the marks.
	slot int
}

// stride is how many words of bits each candidate has.
func (r *ranking) stride() int {
	return (r.walks() + 63) / 64
}

// reserve makes room for every match at once, given the most there can
// be. A phrase may match far fewer, so then the room grows as needed.
func (r *ranking) reserve(most int) {
	if r.all && len(r.q.phrases) == 0 {
		r.found = make([]candidate, 0, most)
		r.marks = make([]uint64, 0, most*r.stride())
	}
}

// gather records a match and which walks were on it.
func (r *ranking) gather(id int64, score float64, number uint64) {
	r.found = append(r.found, candidate{id, score, len(r.found)})
	at := len(r.marks)
	r.marks = append(r.marks, make([]uint64, r.stride())...)
	for i := range r.walks() {
		if r.has(i, number) {
			r.marks[at+i/64] |= 1 << (i % 64)
		}
	}
}

// choose asks keep about the candidates, best first, until it has accepted
// as many as are wanted or none are left. A heap orders only those asked.
func (r *ranking) choose(keep func(id int64) bool) []Hit {
	heap := r.found
	for i := len(heap)/2 - 1; i >= 0; i-- {
		sink(heap, i)
	}
	var hits []Hit
	for len(heap) > 0 && len(hits) < r.limit {
		best, end := heap[0], len(heap)-1
		heap[0] = heap[end]
		heap = heap[:end]
		sink(heap, 0)
		if keep(best.id) {
			hits = append(hits, r.hit(best))
		}
	}
	return hits
}

// hit is a candidate as it is returned.
func (r *ranking) hit(c candidate) Hit {
	at := c.slot * r.stride()
	marked := func(i int) bool {
		return r.marks[at+i/64]&(1<<(i%64)) != 0
	}
	h := Hit{ID: c.id, Score: c.score, Matched: r.matched(marked)}
	r.cover(&h, marked)
	return h
}

// before orders candidates as better orders hits.
func before(a, z candidate) bool {
	return a.score > z.score || a.score == z.score && a.id < z.id
}

// sink moves the candidate at i down until neither child comes before it.
func sink(heap []candidate, i int) {
	for child := 2*i + 1; child < len(heap); child = 2*i + 1 {
		next := child + 1
		if next < len(heap) && before(heap[next], heap[child]) {
			child = next
		}
		if !before(heap[child], heap[i]) {
			return
		}
		heap[i], heap[child] = heap[child], heap[i]
		i = child
	}
}
