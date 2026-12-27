package recall

import (
	"cmp"
	"slices"
	"time"

	"github.com/the-vorrh/karl/search"
)

// Moments whose best matches say the same are given once, as one group.
// The groups shown are the first as their best rank. For each, the matches
// that could stand for it are kept, a few of its first moments', so that one
// gone from the store since it was read is made up for by the next.

const (
	// spareMoments and spareMembers are how many of a group's moments,
	// and of each moment's matches, are kept to stand for it.
	spareMoments = 3
	spareMembers = 8
)

// candidate is a match that may stand for its group.
type candidate struct {
	seen
	id      int64
	words   digest
	ref     digest
	session int32
	matched []string
	has     uint64
}

// earlyMoment is one of a group's first moments.
type earlyMoment struct {
	moment int
	// session is whose it is, or -1 for a match alone.
	session int32
	// count is how many matches it has, and first and last their times.
	count       int
	first, last int64
	// members are its best, the best first.
	members []candidate
}

// group is the moments whose best say the same.
type group struct {
	words digest
	// moments counts them, and first are the first few.
	moments int
	first   []*earlyMoment
	// others are the newest of the group's matches that say what the
	// best does, and said counts all that do.
	others []candidate
	said   int
}

// chosen orders the moments by their best, and gives the first limit groups
// of them.
func (w *walk) chosen(limit int) []*group {
	order := make([]int32, len(w.best))
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, z int32) int {
		return w.compare(w.best[a], w.best[z])
	})
	var groups []*group
	by := map[digest]*group{}
	for _, m := range order {
		_, n := w.at(w.best[m].loc)
		g := by[n.words]
		if g == nil && len(groups) < limit {
			g = &group{words: n.words}
			by[n.words], groups = g, append(groups, g)
		}
		if g == nil {
			continue
		}
		if g.moments++; len(g.first) < spareMoments {
			g.first = append(g.first, &earlyMoment{moment: int(m)})
		}
	}
	return groups
}

// sought is what the third walk looks for.
type sought struct {
	// groups are those shown by what they say, and moments those kept
	// of theirs by number.
	groups  map[digest]*group
	moments map[int]*earlyMoment
}

// collect is the third walk: what each group shown needs.
func (w *walk) collect(groups []*group) error {
	s := sought{map[digest]*group{}, map[int]*earlyMoment{}}
	for _, g := range groups {
		s.groups[g.words] = g
		for _, k := range g.first {
			s.moments[k.moment] = k
		}
	}
	lone := 0
	return w.matches(func(m *search.Match, n note) {
		at := w.moment(n, &lone)
		if g := s.groups[n.words]; g != nil {
			_, best := w.at(w.best[at].loc)
			if best.words == n.words {
				g.say(candidate{seen: w.weigh(m, n), id: m.ID,
					words: n.words, ref: n.ref})
			}
		}
		if k := s.moments[at]; k != nil {
			w.member(k, m, n)
		}
	})
}

// say counts a match that says what its group does, and keeps it if it is
// among the newest.
func (g *group) say(c candidate) {
	g.said++
	newer := func(a, z candidate) int {
		return cmp.Or(cmp.Compare(z.at, a.at),
			compareRefs(a.ref, z.ref))
	}
	place, _ := slices.BinarySearchFunc(g.others, c, newer)
	if most := alsoMost + spareMembers; place < most {
		g.others = slices.Insert(g.others, place, c)
		g.others = g.others[:min(len(g.others), most)]
	}
}

// member counts a match of a moment kept, and keeps it if it is among the
// best.
func (w *walk) member(k *earlyMoment, m *search.Match, n note) {
	if k.count++; k.count == 1 {
		k.first, k.last, k.session = n.at, n.at, -1
		if !lonely(n) {
			k.session = n.session
		}
	}
	k.first, k.last = min(k.first, n.at), max(k.last, n.at)
	c := candidate{seen: w.weigh(m, n)}
	place, _ := slices.BinarySearchFunc(k.members, c,
		func(a, z candidate) int { return w.compare(a.seen, z.seen) })
	if place >= spareMembers {
		return
	}
	c.id, c.words, c.session = m.ID, n.words, n.session
	c.ref = n.ref
	c.matched, c.has = m.Matched(), m.Has
	k.members = slices.Insert(k.members, place, c)
	k.members = k.members[:min(len(k.members), spareMembers)]
}

// when is a noted time, or zero.
func when(at int64) time.Time {
	if at == untimed {
		return time.Time{}
	}
	return time.UnixMicro(at).UTC()
}
