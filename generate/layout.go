package generate

import (
	"math/rand/v2"
	"time"
)

// extraRoles is how many sessions there are beyond two for each name: two
// with no name, two subagents and a fork.
const extraRoles = 5

// teamSize is how many sessions start together and run side by side.
const teamSize = 3

// The time covered is split in two parts with nothing between them, so
// there is an empty stretch a fifth as long as the whole.
const (
	early = 0
	late  = 1
)

// session is one session as laid out.
type session struct {
	// n is its number, and place in Made.sessions.
	n int
	// platform is an index into platforms.
	platform int
	// parent and fork are the sessions it came from, or -1.
	parent, fork int
	// shared is how many first events are those of the fork.
	shared int
	// name is what it is called, and former what it was called first.
	name, former string
	// title is what its conversation is called, or empty.
	title string
	// part is early or late.
	part int
	// start and length are its time, in Unix milliseconds.
	start, length int64
	// events is how many it holds.
	events int
	// plants are the events that are not filler, by index.
	plants map[int]plant
}

// layout settles every session: who, where and when.
func (m *Made) layout() {
	p := m.plan
	r := m.draw(-1, 0)
	given := r.Perm(len(agentNames))
	m.sessions = make([]session, p.Sessions)
	visits := make([]int, p.Names)
	for n := range m.sessions {
		s := &m.sessions[n]
		*s = session{n: n, parent: -1, fork: -1}
		s.plants = map[int]plant{}
		s.events = p.Events / p.Sessions
		if n < p.Events%p.Sessions {
			s.events++
		}
		m.cast(r, s, given, visits)
	}
}

// cast gives a session its part to play. The first sessions are fixed, so
// that every plan has one of each, and the rest are by chance.
func (m *Made) cast(r *rand.Rand, s *session, given []int, visits []int) {
	names := m.plan.Names
	switch at := s.n - 2*names; {
	case at < 0:
		who := s.n % names
		m.named(r, s, who, given, visits, s.n/names)
	case at < 2:
		m.unnamed(r, s, at)
	case at < 4:
		m.sub(r, s, at-2)
	case at == 4:
		m.forked(s, 0)
	default:
		m.chance(r, s, given, visits)
	}
}

// chance casts a session past the fixed ones.
func (m *Made) chance(r *rand.Rand, s *session, given, visits []int) {
	switch kind := r.IntN(5); kind {
	case 0:
		m.unnamed(r, s, r.IntN(2))
	case 1:
		m.sub(r, s, r.IntN(2*m.plan.Names))
	default:
		m.named(r, s, r.IntN(m.plan.Names), given, visits, r.IntN(2))
	}
}

// named is a session of one of the agents, on a platform that differs from
// its last. The second agent's first session was begun under another name.
func (m *Made) named(
	r *rand.Rand, s *session, who int, given, visits []int, part int,
) {
	s.name = agentNames[given[who]]
	if s.n == 1 {
		s.former = formerName
	}
	s.platform = (who + visits[who]) % len(platforms)
	visits[who]++
	s.title = titled(r, s.n)
	s.part = part
	if s.n < teamSize {
		m.team(s)
		return
	}
	m.when(r, s)
}

// unnamed is a session that is no one.
func (m *Made) unnamed(r *rand.Rand, s *session, part int) {
	s.platform = r.IntN(len(platforms))
	s.title = titled(r, s.n)
	s.part = part
	m.when(r, s)
}

// sub is a subagent, at work while its parent is.
func (m *Made) sub(r *rand.Rand, s *session, parent int) {
	p := &m.sessions[parent]
	s.parent, s.platform, s.part = p.n, p.platform, p.part
	s.length = p.length / 4
	s.start = p.start + s.length + r.Int64N(s.length+1)
}

// forked is a second session holding the first half of another.
func (m *Made) forked(s *session, from int) {
	p := &m.sessions[from]
	s.fork, s.platform, s.part = p.n, p.platform, p.part
	s.start, s.length = p.start, p.length
	s.shared = s.events / 2 / blockSize * blockSize
}

// part is the start and length of the early or the late part.
func (m *Made) part(which int) (int64, int64) {
	from := m.plan.From.UnixMilli()
	whole := m.plan.To.UnixMilli() - from
	each := whole * 2 / 5
	if which == early {
		return from, each
	}
	return from + whole - each, each
}

// team puts a session into the time the team shares.
func (m *Made) team(s *session) {
	from, length := m.part(early)
	s.start, s.length = from+length/4, length/8
}

// when puts a session somewhere in its part of the time.
func (m *Made) when(r *rand.Rand, s *session) {
	from, length := m.part(s.part)
	s.length = length/16 + r.Int64N(length/16+1)
	s.start = from + r.Int64N(length-s.length)
}

// timeOf is when the i-th event of a session happened.
func (m *Made) timeOf(s *session, i int) time.Time {
	n := int64(s.events)
	at := s.start + s.length*int64(i)/n
	if step := s.length / n; step > 1 {
		at += m.draw(s.n, -1-i).Int64N(step)
	}
	return time.UnixMilli(at).UTC()
}

// titled is a title for every third session.
func titled(r *rand.Rand, n int) string {
	if n%3 != 0 {
		return ""
	}
	return "the " + pick(r, adjectives) + " " + pick(r, nouns) + " talk"
}
