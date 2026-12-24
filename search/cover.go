package search

import (
	"math"
	"math/bits"
	"slices"
	"strings"
)

// A query asks for things, one for each word or compound in it. A document
// covers the share of them it has, each counted by how rare it is, so that
// missing the telling word costs more than missing a common one.

const (
	// stemCover is what having only another form of a word covers of it.
	// It is under one so that a line with the word as asked covers more,
	// and close to one so that two words by stem beat one as written.
	stemCover = 0.9
	// asksMost is how many asks are told apart. Those past it still count
	// toward the share covered.
	asksMost = 64
)

// ask is one thing a query asks for.
type ask struct {
	// text is it as written, folded.
	text string
	// whole is the term for it as written, or -1.
	whole int
	// stem is the stem that stands in for it, or empty.
	stem string
	// poss is the term it has without a possessive s, or -1.
	poss int
	// parts are the terms of its words, when it is a compound.
	parts []int
}

// plan is an ask as one search can weigh it.
type plan struct {
	// whole is the walk for it as written, or -1.
	whole int
	// near are walks that show another form of it.
	near []int
	// parts are walks of its words.
	parts []int
	// share is what all its parts are worth without the whole.
	share float64
	// weight is how rare it is.
	weight float64
}

// Asks lists what a query asks for, in order. Bit i of a hit's Has says
// whether it has the i'th.
func Asks(text string) []string {
	q := parse(text)
	asks := make([]string, 0, len(q.asks))
	for _, a := range q.asks {
		asks = append(asks, a.text)
	}
	return asks[:min(len(asks), asksMost)]
}

// seekAsk notes what one run asks for. The same thing asked twice is one.
func (q *query) seekAsk(g group, loose bool) {
	if g.stopped() && !g.shown {
		return
	}
	text := g.whole
	if text == "" {
		text = strings.Join(g.words, "")
	}
	same := func(a ask) bool { return a.text == text }
	i := slices.IndexFunc(q.asks, same)
	if i < 0 {
		i = len(q.asks)
		q.asks = append(q.asks, q.newAsk(g, text))
	}
	if s, ok := g.stem(); ok && loose {
		q.asks[i].stem = s
	}
}

// newAsk finds the terms that a run's ask can be met by.
func (q *query) newAsk(g group, text string) ask {
	a := ask{text: text, whole: -1, poss: -1}
	if i, found := q.index[g.whole]; found {
		a.whole = i
	}
	stem, found := strings.CutSuffix(g.whole, "'s")
	if i, known := q.index[stem]; found && known {
		a.poss = i
	}
	if g.plain() {
		return a
	}
	terms := g.words
	if g.whole == "" {
		terms = g.main
	}
	for _, t := range terms {
		if i, known := q.index[t]; known {
			a.parts = append(a.parts, i)
		}
	}
	return a
}

// planAsks works out which walks meet each ask, and how rare each is.
func (r *ranking) planAsks(stems map[string][]int) {
	for _, a := range r.q.asks {
		p := plan{whole: a.whole, parts: a.parts, share: partShare}
		if a.stem != "" {
			p.near = stems[a.stem]
		}
		if a.poss >= 0 {
			p.near = append(slices.Clone(p.near), a.poss)
		}
		// A run with no form of its own is nothing but its parts.
		if a.whole < 0 {
			p.share = 1
		}
		p.weight = r.rarity(p)
		r.plans = append(r.plans, p)
	}
}

// rarity is the idf of an ask: of the documents having it in some form,
// or failing that, of those having its rarest word.
func (r *ranking) rarity(p plan) float64 {
	have := 0
	for _, i := range append([]int{p.whole}, p.near...) {
		if i >= 0 {
			have = max(have, r.streams[i].holders)
		}
	}
	for _, i := range p.parts {
		if n := r.streams[i].holders; have == 0 || p.whole < 0 {
			have = n
		}
	}
	count := float64(r.count)
	return math.Log(1 + (count-float64(have)+0.5)/(float64(have)+0.5))
}

// covered is how much of one ask a document has, from 0 to 1.
func (p plan) covered(on func(i int) bool) float64 {
	if p.whole >= 0 && on(p.whole) {
		return 1
	}
	if slices.ContainsFunc(p.near, on) {
		return stemCover
	}
	if len(p.parts) == 0 {
		return 0
	}
	had := 0
	for _, i := range p.parts {
		if on(i) {
			had++
		}
	}
	return p.share * float64(had) / float64(len(p.parts))
}

// cover sets the share of the query a hit has, and which asks.
func (r *ranking) cover(h *Hit, on func(i int) bool) {
	sum, whole := 0.0, 0.0
	for i, p := range r.plans {
		c := p.covered(on)
		sum += p.weight * c
		whole += p.weight
		if c >= stemCover && i < asksMost {
			h.Has |= 1 << i
		}
	}
	if whole > 0 {
		h.Cover = sum / whole
	}
}

// All reports whether a hit has every one of the asks.
func All(has uint64, asks int) bool {
	return bits.OnesCount64(has) >= min(asks, asksMost)
}
