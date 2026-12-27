package recall

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// A sieve applies a span to events the index knows, as the store's Among
// does to events it holds. Among is the definition, and a test holds the
// two equal.

// party is what a span makes of a set of holders.
type party struct {
	// judged is set once it has been worked out.
	judged bool
	// in says a session the span follows is among them.
	in bool
	// names and platforms are those of the followed holders, each once.
	names, platforms []string
	// sub says every followed holder is a subagent.
	sub bool
}

// sieve is a span made ready to be applied.
type sieve struct {
	roster *roster
	// followed says, of each seat, whether the span follows it.
	followed []bool
	kinds    []stream.Kind
	roles    []vulturev1.Role
	said     []stream.Speaker
	// from and to bound the time in microseconds, when timed says either
	// was asked.
	from, to int64
	timed    bool
	// parties are the sets judged so far.
	parties []party
}

// sieve readies a span, as the sessions stand.
func (st *state) sieve(span stream.Span) *sieve {
	return st.roster.sieve(span)
}

// sieve readies a span.
func (ro *roster) sieve(span stream.Span) *sieve {
	s := &sieve{roster: ro, followed: ro.follow(span),
		kinds: span.Kinds, roles: span.Roles, said: span.Said,
		from: untimed, to: int64(^uint64(0) >> 1),
		timed:   !span.From.IsZero() || !span.To.IsZero(),
		parties: make([]party, len(ro.sets))}
	if !span.From.IsZero() {
		s.from = ceil(span.From)
	}
	if !span.To.IsZero() {
		s.to = ceil(span.To)
	}
	return s
}

// ceil is the first microsecond not before t, which bounds stored times,
// cut as they are to the microsecond, as t itself would.
func ceil(t time.Time) int64 {
	cut := t.Truncate(time.Microsecond)
	if cut.Before(t) {
		cut = cut.Add(time.Microsecond)
	}
	return cut.UnixMicro()
}

// follow says which seats a span looks among.
func (ro *roster) follow(span stream.Span) []bool {
	in := make([]bool, len(ro.seats))
	if len(span.Who) == 0 {
		for i := range ro.seats {
			in[i] = span.Subs || ro.seats[i].Parent == ""
		}
		return in
	}
	keys, names := map[string]bool{}, map[string]bool{}
	for _, who := range span.Who {
		keys[who.Session], names[who.Name] = true, true
	}
	delete(keys, "")
	delete(names, "")
	for i := range ro.seats {
		s := &ro.seats[i]
		byName := names[s.Called] && (span.Subs || s.Parent == "")
		in[i] = keys[s.Key] || byName
	}
	if span.Subs {
		ro.descend(in)
	}
	return in
}

// descend takes in the subagents of whoever is followed, and theirs.
func (ro *roster) descend(in []bool) {
	type of struct{ platform, native string }
	children := map[of][]int{}
	var next []int
	for i := range ro.seats {
		if s := &ro.seats[i]; s.Parent != "" {
			k := of{s.Platform, s.Parent}
			children[k] = append(children[k], i)
		}
		if in[i] {
			next = append(next, i)
		}
	}
	for len(next) > 0 {
		s := &ro.seats[next[0]]
		next = next[1:]
		for _, child := range children[of{s.Platform, s.Native}] {
			if !in[child] {
				in[child], next = true, append(next, child)
			}
		}
	}
}

// party judges a set of holders.
func (s *sieve) party(set int32) *party {
	p := &s.parties[set]
	if p.judged {
		return p
	}
	p.judged, p.sub = true, true
	for _, n := range s.roster.sets[set] {
		if !s.followed[n] {
			continue
		}
		p.in = true
		seat := &s.roster.seats[n]
		p.sub = p.sub && seat.Parent != ""
		if !slices.Contains(p.names, seat.Called) {
			p.names = append(p.names, seat.Called)
		}
		if !slices.Contains(p.platforms, seat.Platform) {
			p.platforms = append(p.platforms, seat.Platform)
		}
	}
	return p
}

// takes reports whether an event of a kind, role and time, held by a set,
// is in the span.
func (s *sieve) takes(n note) bool {
	switch {
	case len(s.kinds) > 0 &&
		!slices.Contains(s.kinds, stream.Kind(n.kind)):
		return false
	case len(s.roles) > 0 &&
		!slices.Contains(s.roles, vulturev1.Role(n.role)):
		return false
	case s.timed && (n.at == untimed || n.at < s.from || n.at >= s.to):
		return false
	}
	p := s.party(n.held)
	return p.in && (len(s.said) == 0 ||
		slices.Contains(s.said, stream.Sent(n.by, p.sub)))
}

// counts are a tally being made.
type counts struct {
	// sets counts the events held by each set.
	sets   map[int32]int
	months map[int]int
}

// narrow keeps those of the documents, noted in step with their ids, that
// the span takes in, in the order given, with the tally of them.
func (st *state) narrow(
	ids []int64, notes []note, span stream.Span,
) ([]int64, store.Tally) {
	s := st.sieve(span)
	kept := make([]int64, 0, len(ids))
	all := counts{map[int32]int{}, map[int]int{}}
	for i, id := range ids {
		n := notes[i]
		if !s.takes(n) {
			continue
		}
		kept = append(kept, id)
		all.sets[n.held]++
		all.months[monthOf(n.at)]++
	}
	return kept, all.tally(s)
}

// monthOf numbers the month of a time in UTC, with zero for no time.
func monthOf(at int64) int {
	if at == untimed {
		return 0
	}
	year, month, _ := time.UnixMicro(at).UTC().Date()
	return year*12 + int(month) - 1
}

// monthName writes a numbered month as 2024-07.
func monthName(month int) string {
	if month == 0 {
		return ""
	}
	first := time.Month(month%12 + 1)
	day := time.Date(month/12, first, 1, 0, 0, 0, 0, time.UTC)
	return day.Format("2006-01")
}

// tally writes the counts as the store does.
func (c counts) tally(s *sieve) store.Tally {
	who, platforms := map[string]int{}, map[string]int{}
	for set, n := range c.sets {
		p := s.party(set)
		for _, name := range p.names {
			who[name] += n
		}
		for _, platform := range p.platforms {
			platforms[platform] += n
		}
	}
	months := map[string]int{}
	for month, n := range c.months {
		months[monthName(month)] += n
	}
	return store.Tally{Who: sorted(who), Months: sorted(months),
		Platforms: sorted(platforms)}
}

// sorted is some counts, largest first and then by value.
func sorted(n map[string]int) []store.Count {
	var all []store.Count
	for value, count := range n {
		all = append(all, store.Count{Value: value, N: count})
	}
	slices.SortFunc(all, func(a, z store.Count) int {
		return cmp.Or(z.N-a.N, strings.Compare(a.Value, z.Value))
	})
	return all
}

// Called are the names sessions are called, each once, as of the last
// follow.
func (r *Recall) Called() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var names []string
	for _, s := range r.cur.roster.seats {
		if s.Called != "" {
			names = append(names, s.Called)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
