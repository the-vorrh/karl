package recall

import (
	"bytes"
	"cmp"
	"maps"
	"math"
	"slices"

	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/stream"
)

// A question is answered by walking its matches, which keeps none of them.
// The first walk counts them and keeps the time of each, by session, from
// which the moments follow.
//
// The second finds the best of each moment, and the third takes up what
// the lines shown need. So an answer takes some bytes for each moment and
// eight for each match.

// asksBelow marks, in a share of at most a billion billionths, a match that
// only asks.
const asksBelow = 1 << 31

// seen is a match as moments are ranked by it.
type seen struct {
	score float64
	at    int64
	// cover is the share of the question it has, in billionths, with
	// asksBelow set on what only asks.
	cover uint32
	// loc is its place among all the documents.
	loc uint32
}

// walk is one question being answered from a state.
type walk struct {
	st    *snapshot
	parts []*search.Part
	// between is called after the first walk of matches.
	between func()
	// places numbers the documents, and err is what went wrong in
	// placing one.
	places places
	err    error
	// takes is the span, with subagents those a span without them
	// leaves out, and unsigned those of no known sender.
	takes, helpers, unsigned *sieve
	// found counts every match, total those taken, more those only
	// subagents have,
	// and nameless those of no known sender.
	found, total, more, nameless int
	// lookups says those that only looked into history are taken too,
	// and left counts those passed over.
	lookups bool
	left    int
	// has is every ask some match has, and complete that one had all.
	has      uint64
	complete bool
	tally    counts
	// times are those of each session's matches, and lone counts the
	// matches that are moments of their own.
	times map[int32][]int64
	lone  int
	// starts is where each session's moments begin among its times,
	// base the number of its first moment, and best that of each.
	starts map[int32][]int
	base   map[int32]int
	best   []seen
}

// note is the note of a match.
func (w *walk) note(m *search.Match) note {
	if m.Part == search.InMemory {
		return w.st.docs[m.ID]
	}
	return w.st.pieces[m.Part].note(m.Number)
}

// loc is where a match is, memory being the part after the last.
func (w *walk) loc(m *search.Match) uint32 {
	part := m.Part
	if part == search.InMemory {
		part = len(w.parts)
	}
	at, err := w.places.of(part, m.Number)
	if err != nil {
		w.err = err
	}
	return at
}

// at gives the event and the note of the match placed.
func (w *walk) at(loc uint32) (int64, note) {
	part, number := w.places.find(loc)
	if part == len(w.parts) {
		id := w.st.words.ID(number)
		return id, w.st.docs[id]
	}
	p := w.st.pieces[part]
	return p.segment().ID(number), p.note(number)
}

// matches shows do every match the span takes, with its note.
func (w *walk) matches(do func(m *search.Match, n note)) error {
	return w.st.words.Each(w.parts,
		func(m *search.Match) {
			if n := w.note(m); w.takes.takes(n) && !w.hidden(n) {
				do(m, n)
			}
		})
}

// hidden reports whether a match is a lookup not asked for.
func (w *walk) hidden(n note) bool { return n.lookup && !w.lookups }

// count is the first walk.
func (w *walk) count(asks int) error {
	w.times = map[int32][]int64{}
	w.tally = counts{map[int32]int{}, map[int]int{}}
	return w.st.words.Each(w.parts,
		func(m *search.Match) {
			w.found++
			n := w.note(m)
			if w.hidden(n) {
				if w.takes.takes(n) {
					w.left++
				}
				return
			}
			w.besides(n)
			if !w.takes.takes(n) {
				return
			}
			w.total++
			w.has |= m.Has
			w.complete = w.complete || search.All(m.Has, asks)
			w.tally.sets[n.held]++
			w.tally.months[monthOf(n.at)]++
			if lonely(n) {
				w.lone++
				return
			}
			w.times[n.session] = append(w.times[n.session], n.at)
		})
}

// besides counts a match among those the span leaves out.
func (w *walk) besides(n note) {
	if w.helpers != nil && w.helpers.takes(n) {
		w.more++
	}
	if w.unsigned != nil && w.unsigned.takes(n) {
		w.nameless++
	}
}

// lonely reports whether a match is a moment of its own.
func lonely(n note) bool { return n.at == untimed || n.session < 0 }

// cut divides each session's times where it was quiet too long, and makes
// room for the best of each moment.
func (w *walk) cut() {
	w.starts, w.base = map[int32][]int{}, map[int32]int{}
	moments := 0
	// In the sessions' order, so that a moment has the same number each
	// time a question is walked.
	for _, session := range slices.Sorted(maps.Keys(w.times)) {
		times := w.times[session]
		slices.Sort(times)
		starts := []int{0}
		for i := 1; i < len(times); i++ {
			if times[i]-times[i-1] > MomentGap.Microseconds() {
				starts = append(starts, i)
			}
		}
		w.starts[session], w.base[session] = starts, moments
		moments += len(starts)
	}
	w.best = make([]seen, moments+w.lone)
}

// moment numbers the moment of a match. Those alone are numbered after the
// sessions' in the order they are walked, lone counting them.
func (w *walk) moment(n note, lone *int) int {
	if lonely(n) {
		*lone++
		return len(w.best) - w.lone + *lone - 1
	}
	times, starts := w.times[n.session], w.starts[n.session]
	after, _ := slices.BinarySearchFunc(starts, n.at,
		func(start int, at int64) int {
			return cmp.Or(cmp.Compare(times[start], at), -1)
		})
	return w.base[n.session] + after - 1
}

// compare puts the better match first: by how much of the question it has,
// by score, what tells before what only asks, the newer first and the
// undated last, and then by ref.
func (w *walk) compare(a, z seen) int {
	by := cmp.Or(cmp.Compare(z.cover&^asksBelow, a.cover&^asksBelow),
		cmp.Compare(billionths(z.score), billionths(a.score)),
		cmp.Compare(a.cover&asksBelow, z.cover&asksBelow),
		cmp.Compare(z.at, a.at))
	if by != 0 {
		return by
	}
	_, x := w.at(a.loc)
	_, y := w.at(z.loc)
	return bytes.Compare(x.ref[:], y.ref[:])
}

// weigh is a match as it is ranked.
func (w *walk) weigh(m *search.Match, n note) seen {
	// A share is at most one, and so at most a billion billionths.
	cover := uint32(min(max(billionths(m.Cover), 0), 1_000_000_000))
	if n.asks {
		cover |= asksBelow
	}
	return seen{score: m.Score, at: n.at, cover: cover, loc: w.loc(m)}
}

// rank is the second walk: the best of each moment.
func (w *walk) rank() error {
	lone := 0
	filled := make([]bool, len(w.best))
	return w.matches(func(m *search.Match, n note) {
		at, one := w.moment(n, &lone), w.weigh(m, n)
		if !filled[at] || w.compare(one, w.best[at]) < 0 {
			filled[at], w.best[at] = true, one
		}
	})
}

// place numbers the documents of the parts and then of memory.
func (w *walk) place() (err error) {
	lengths := make([]int, 0, len(w.parts)+1)
	for _, p := range w.parts {
		lengths = append(lengths, p.Segment().Len())
	}
	w.places, err = runOf(append(lengths, 0))
	return err
}

// span readies the sieves of a span.
func (w *walk) span(span stream.Span) {
	w.takes = w.st.sieve(span)
	if !span.Subs {
		subs := span
		subs.Subs = true
		w.helpers = w.st.sieve(subs)
	}
	if slices.Contains(span.Said, stream.Person) &&
		!slices.Contains(span.Said, stream.Unknown) {
		unsigned := span
		unsigned.Said = []stream.Speaker{stream.Unknown}
		w.unsigned = w.st.sieve(unsigned)
	}
}

// billionths rounds a number so that equal ones compare equal, however
// they were added up.
func billionths(f float64) int64 {
	return int64(math.Round(f * 1e9))
}
