package recall

import (
	"cmp"
	"slices"
	"time"
)

// MomentGap is the longest quiet, from one match to the next, within a
// moment.
const MomentGap = 30 * time.Minute

// member is a matching event as grouping sees it.
type member struct {
	id int64
	// rank is its place among all the matches, best first.
	rank int
	note note
}

// moment is matches of one session close in time, best first.
type moment []member

// moments groups the matching events, which come best first, and returns
// the groups ranked by their best.
func moments(matched []member) []moment {
	var all []moment
	sessions := map[int32][]member{}
	for _, m := range matched {
		if m.note.at == untimed || m.note.session < 0 {
			all = append(all, moment{m})
			continue
		}
		sessions[m.note.session] = append(sessions[m.note.session], m)
	}
	for _, members := range sessions {
		all = append(all, split(members)...)
	}
	slices.SortFunc(all, func(a, b moment) int {
		return cmp.Compare(a[0].rank, b[0].rank)
	})
	return all
}

// split cuts one session's matches where it was quiet too long.
func split(members []member) []moment {
	byRank := func(a, b member) int { return a.rank - b.rank }
	slices.SortFunc(members, func(a, b member) int {
		return cmp.Or(cmp.Compare(a.note.at, b.note.at), a.rank-b.rank)
	})
	var all []moment
	start := 0
	for i := 1; i <= len(members); i++ {
		if i < len(members) && near(members[i-1], members[i]) {
			continue
		}
		m := moment(members[start:i:i])
		slices.SortFunc(m, byRank)
		all = append(all, m)
		start = i
	}
	return all
}

// near tells whether a match follows another soon enough to join it.
func near(a, b member) bool {
	return b.note.at-a.note.at <= MomentGap.Microseconds()
}

// fold gathers moments whose best say the same, keeping the order of the
// best.
func fold(all []moment) [][]moment {
	var groups [][]moment
	at := map[digest]int{}
	for _, m := range all {
		i, seen := at[m[0].note.words]
		if !seen {
			i = len(groups)
			at[m[0].note.words] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], m)
	}
	return groups
}

// bounds are the times of the first and last of a moment, or zero.
func (m moment) bounds() (first, last time.Time) {
	if m[0].note.at == untimed {
		return first, last
	}
	lo, hi := m[0].note.at, m[0].note.at
	for _, each := range m {
		lo, hi = min(lo, each.note.at), max(hi, each.note.at)
	}
	return time.UnixMicro(lo).UTC(), time.UnixMicro(hi).UTC()
}
