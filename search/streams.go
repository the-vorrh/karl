package search

import (
	"math"
	"slices"
)

// stream is one walk through a list. The walks for the query's terms come
// first, in step with them, then those for stems.
//
// What it is and what it weighs are worked out once, over every part, and
// then it is walked through each part in turn.
type stream struct {
	// term is what the list is of.
	term string
	// cursor is where the walk has got to.
	cursor
	// live says the cursor is on an entry.
	live bool
	// closes says this is the last walk that counts as one term: its
	// count and those just before it are scored together.
	closes bool
	// gain is the term's weight times its rarity, or zero for a walk that
	// only says what a document holds.
	gain float64
	// report is what a document on this walk has matched, or empty.
	report string
	// also is one more than the index of a walk whose count belongs to
	// this term as well, or zero.
	also int
	// holders is how many documents have the term, for coverage.
	holders int
	// decoded holds the entry's places once a phrase has needed them.
	decoded []span
}

// formWalk is a walk of one other word of a stem. It only says which
// words a hit holds, so it is moved only when there is a hit to ask of.
type formWalk struct {
	// cursor is where the walk has got to.
	cursor
	// live says the cursor is on an entry.
	live bool
	// word is the word walked.
	word string
	// under is the walk of the stem, without which the word cannot be a
	// match.
	under int
}

// open works out every walk the query needs, and what each weighs.
func (r *ranking) open() {
	words := uint64(0)
	for _, p := range r.parts {
		docs, have := p.size()
		r.count, words = r.count+docs, words+have
	}
	r.mean = float64(words) / float64(max(r.count, 1))
	bound := 0
	for i, term := range r.q.terms {
		have := r.holders(term)
		bound += have
		r.streams = append(r.streams, stream{
			term: term, closes: true, report: term, holders: have,
			gain: r.gain(r.q.weights[i], have),
		})
	}
	stems := map[string][]int{}
	for _, want := range r.q.stems {
		first := len(r.streams)
		have := r.openStem(want)
		bound += have
		stems[want.stem] = r.stemWalks(want.stem, first, have)
	}
	r.planAsks(stems)
	r.reserve(min(bound, r.count))
}

// load puts every walk at the start of its list in the n-th part.
func (r *ranking) load(n int, p part) {
	r.part, r.n = p, n
	if p == r.memory {
		r.n = InMemory
	}
	for i := range r.streams {
		s := &r.streams[i]
		s.cursor, s.live = cursor{rest: p.entries(s.term)}, false
		s.decoded = s.decoded[:0]
		if s.live = s.next(); !s.live {
			s.whole()
		}
	}
	for i := range r.forms {
		f := &r.forms[i]
		f.cursor = cursor{rest: p.entries(f.word)}
		if f.live = f.next(); !f.live {
			f.whole()
		}
	}
}

// holders counts the live documents that have a term, in every part.
func (r *ranking) holders(term string) int {
	n := 0
	for _, p := range r.parts {
		n += p.holders(term)
	}
	return n
}

// stemWalks lists the walks that show a form of a stem: those opened for
// it from first on, and the stem's own if it was asked for.
func (r *ranking) stemWalks(stem string, first, have int) []int {
	var walks []int
	for i := first; i < len(r.streams); i++ {
		r.streams[i].holders = have
		walks = append(walks, i)
	}
	if i, asked := r.q.index[stem]; asked {
		walks = append(walks, i)
	}
	return walks
}

// gain is a weight times how rare a term is in the whole index.
func (r *ranking) gain(weight float64, have int) float64 {
	if have == 0 {
		return 0
	}
	count, n := float64(r.count), float64(have)
	return weight * math.Log(1+(count-n+0.5)/(n+0.5))
}

// openStem walks the documents holding any word of a stem: those that
// spell it, by the walk already made if it was asked for, and those with
// another word of it. It returns how many.
func (r *ranking) openStem(want sought) int {
	marked := stemMark + want.stem
	others := r.holders(marked)
	// With no other word there, and only the stem itself asked for, the
	// stem is just that word again.
	if others == 0 && !want.other {
		return 0
	}
	have := min(others+r.holders(want.stem), r.count)
	othersWalk := stream{
		term: marked, closes: true, gain: r.gain(want.weight, have),
	}
	if i, asked := r.q.index[want.stem]; asked {
		othersWalk.also = i + 1
	} else {
		r.streams = append(r.streams,
			stream{term: want.stem, report: want.stem})
	}
	r.streams = append(r.streams, othersWalk)
	r.openForms(want.stem, len(r.streams)-1)
	return have
}

// openForms readies a walk of each other word of a stem.
func (r *ranking) openForms(stem string, under int) {
	var words []string
	for _, p := range r.parts {
		words = p.forms(words, stem)
	}
	slices.Sort(words)
	for _, word := range slices.Compact(words) {
		if _, asked := r.q.index[word]; asked {
			continue
		}
		r.forms = append(r.forms, formWalk{word: word, under: under})
	}
}

// walks counts every walk, of terms and then of forms.
func (r *ranking) walks() int {
	return len(r.streams) + len(r.forms)
}

// has reports whether walk i has the document, which must not come
// before one already asked about.
func (r *ranking) has(i int, number uint64) bool {
	if i < len(r.streams) {
		return r.on(i, number)
	}
	f := &r.forms[i-len(r.streams)]
	if !r.on(f.under, number) {
		return false
	}
	for f.live && f.doc < number {
		f.live = f.next()
	}
	f.whole()
	return f.live && f.doc == number
}

// matched lists what the walks that have a document report, once each.
func (r *ranking) matched(on func(i int) bool) []string {
	var words []string
	for i := range r.walks() {
		if w := r.reported(i); w != "" && on(i) {
			words = appendOnce(words, w)
		}
	}
	return words
}

// appendOnce appends a word unless it is there already.
func appendOnce(words []string, w string) []string {
	if slices.Contains(words, w) {
		return words
	}
	return append(words, w)
}

// reported is the word walk i speaks for, or empty.
func (r *ranking) reported(i int) string {
	if i < len(r.streams) {
		return r.streams[i].report
	}
	return r.forms[i-len(r.streams)].word
}
