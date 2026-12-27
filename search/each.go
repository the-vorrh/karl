package search

import "github.com/the-vorrh/karl/search/segment"

// Held.Each shows every match of a query, keeping none: what it takes does
// not grow with how many there are.

// Match is a document that answers a query, as Each finds it. It is good
// only while it is being shown.
type Match struct {
	// ID is the number the document was added under.
	ID int64
	// Score is its BM25 score, Cover the share of the query it has, and
	// Has a bit for each of Asks it has, all as a Hit's.
	Score, Cover float64
	Has          uint64
	// Part and Number say where it is, as a Hit's do.
	Part, Number int
	r            *ranking
	on           func(i int) bool
	number       uint64
}

// Matched lists the query terms found in the document, as a Hit's does. It
// makes the list when asked.
func (m *Match) Matched() []string { return m.r.matched(m.on) }

// show shows one match.
func (r *ranking) show(id int64, score float64, number uint64) {
	m := &r.seen
	m.number = number
	h := Hit{}
	r.cover(&h, m.on)
	m.ID, m.Score, m.Cover, m.Has = id, score, h.Cover, h.Has
	m.Part, m.Number = r.n, segment.IntOf(number)
	r.each(m)
}
