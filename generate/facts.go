package generate

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/the-vorrh/karl/stream"
)

const (
	// maxRounds bounds how many of each fact there are, since there are
	// only so many things to have facts about.
	maxRounds = 16
	// sessionsPerRound and eventsPerRound are how large a plan is for each
	// further one of each fact.
	sessionsPerRound = 12
	eventsPerRound   = 2000
)

// plant is an event that is not filler.
type plant struct {
	// text replaces the filler.
	text string
	// tool replaces a call's tool, when set.
	tool string
}

// spot is where something was planted.
type spot struct {
	// s is the session that holds it first.
	s *session
	// i is its index there.
	i int
}

// topic is what a fact is about.
type topic struct {
	// project and subject are indexes into projects and subjects.
	project, subject int
}

// planter places facts and writes the questions about them.
type planter struct {
	m *Made
	r *rand.Rand
	// free are the topics not yet used, in the order to use them.
	free []topic
}

// plantAll plants every round of facts.
func (m *Made) plantAll() {
	p := &planter{m: m, r: m.draw(-2, 0)}
	for _, n := range p.r.Perm(len(projects) * len(subjects)) {
		p.free = append(p.free,
			topic{n / len(subjects), n % len(subjects)})
	}
	rounds := max(m.plan.Sessions/sessionsPerRound,
		m.plan.Events/eventsPerRound)
	for round := range min(max(rounds, 1), maxRounds) {
		p.decision(round)
		p.change()
		p.edit()
		p.note()
		p.paste()
		p.helper()
		p.unsaid()
	}
}

// claim uses up the next topic.
func (p *planter) claim() (string, string) {
	t := p.free[0]
	p.free = p.free[1:]
	return projects[t.project], subjects[t.subject]
}

// beside is a project that no question is about, for a fact that looks
// like one asked after and is not it.
func (p *planter) beside() string {
	return pick(p.r, elsewhere)
}

// two picks two different members of a list.
func (p *planter) two(from []string) (string, string) {
	order := p.r.Perm(len(from))
	return from[order[0]], from[order[1]]
}

// sessionsWhere lists the sessions that pass, in an order of chance. A
// fork is never one, so that a fact has one home.
func (p *planter) sessionsWhere(pass func(*session) bool) []*session {
	var found []*session
	for _, n := range p.r.Perm(len(p.m.sessions)) {
		if s := &p.m.sessions[n]; s.fork < 0 && pass(s) {
			found = append(found, s)
		}
	}
	return found
}

// top is every session that is not a subagent or a fork.
func (p *planter) top() []*session {
	return p.sessionsWhere(func(s *session) bool { return s.parent < 0 })
}

// agents is the named sessions of one part of the time.
func (p *planter) agents(part int) []*session {
	return p.sessionsWhere(func(s *session) bool {
		return s.name != "" && s.part == part
	})
}

// place plants into the first of the sessions with room for it, at or
// after a place chosen by chance.
func (p *planter) place(among []*session, what slot, put plant) spot {
	for _, s := range among {
		from := p.r.IntN(s.events)
		for n := range s.events {
			i := (from + n) % s.events
			if p.open(s, i, what) {
				s.plants[i] = put
				return spot{s, i}
			}
		}
	}
	panic("generate: no room for a fact")
}

// roomy is those of the sessions with room for a fact of this sort.
func (p *planter) roomy(among []*session, what slot) []*session {
	return slices.DeleteFunc(slices.Clone(among), func(s *session) bool {
		for i := range s.events {
			if p.open(s, i, what) {
				return false
			}
		}
		return true
	})
}

// open says whether a fact of this sort can go at i. A call needs the
// result after it too.
func (p *planter) open(s *session, i int, what slot) bool {
	if _, taken := s.plants[i]; taken || p.m.slotOf(s, i) != what {
		return false
	}
	if what != calls {
		return true
	}
	_, taken := s.plants[i+1]
	return !taken && i+1 < s.events
}

// keys names what was planted at the spots.
func (p *planter) keys(spots ...spot) []string {
	var keys []string
	for _, at := range spots {
		keys = append(keys, p.m.keyOf(at.s, at.i))
	}
	return keys
}

// ask adds a question to the answer key.
func (p *planter) ask(q Question) {
	p.m.questions = append(p.m.questions, q)
}

// by is the span of everything one agent said.
func by(name string) stream.Span {
	return stream.Span{Who: []stream.Who{{Name: name}}}
}

// words is a plant of the text so formatted.
func words(format string, args ...any) plant {
	return plant{text: fmt.Sprintf(format, args...)}
}
