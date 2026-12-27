package generate

import (
	"fmt"
	"time"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// A message delivered mid-task has no role and no kind. These are of the
// forms a harness writes, in the shares one real session had: of sixty,
// forty task notices, nine from other agents and eleven the person's. A
// subagent's are from the agent that runs it, with no form of their own.
const (
	finished = 40
	peers    = 9
	sent     = 11
)

// delivery is the k-th message delivered to a session: its words, and who
// sent it.
func (m *Made) delivery(s *session, k int) (string, stream.Speaker) {
	r := m.draw(s.n, 1<<29+k)
	words := passage(r)
	if s.parent >= 0 {
		return words, stream.Agent
	}
	switch n := r.IntN(finished + peers + sent); {
	case n < finished:
		const notice = "<task-notification>\n<task-id>made-%d" +
			"</task-id>\n%s"
		return fmt.Sprintf(notice, k, words), stream.Harness
	case n < finished+peers:
		const from = `<agent-message from="made-%d">%s</agent-message>`
		return fmt.Sprintf(from, k, words), stream.Agent
	}
	return words, stream.Person
}

// midKey names the k-th message delivered to a session.
func (m *Made) midKey(s *session, k int) string {
	return fmt.Sprintf("made-%x/%d/mid/%d", m.plan.Seed, s.n, k)
}

// Delivered says who sent each delivered message, by its key.
func (m *Made) Delivered() map[string]stream.Speaker {
	all := map[string]stream.Speaker{}
	for i := range m.sessions {
		s := &m.sessions[i]
		for k := range m.plan.Delivered {
			_, from := m.delivery(s, k)
			all[m.midKey(s, k)] = from
		}
	}
	return all
}

// deliver gives a session's delivered messages, after its own events, their
// times spread through it.
func (w *writer) deliver() {
	for k := range w.m.plan.Delivered {
		i := (k + 1) * w.s.events / (w.m.plan.Delivered + 1)
		at := w.m.timeOf(w.s, i).Add(time.Millisecond)
		text, _ := w.m.delivery(w.s, k)
		w.give(w.m.midKey(w.s, k), "", at, mid(at, text))
	}
}

// made makes an event once its cite is known.
type made func(*vulturev1.Cite) *vulturev1.Event

// mid makes a delivered message, a turn with no role or kind.
func mid(at time.Time, text string) made {
	return func(c *vulturev1.Cite) *vulturev1.Event {
		when := timestamppb.New(at)
		turn := vulturev1.Turn_builder{
			Cite: c, Time: when, Texts: []string{text}}
		return vulturev1.Event_builder{Turn: turn.Build()}.Build()
	}
}
