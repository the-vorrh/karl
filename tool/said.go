package tool

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// Whose words by asks for. A summary is the agent's, written by it.
var (
	personSaid = []stream.Speaker{stream.Person}
	agentSaid  = []stream.Speaker{stream.Agent, stream.Summary}
)

// person is what the one person here is called.
func (q *question) person() string {
	return cmp.Or(label(q.karl.Person, nameMost), "person")
}

// isPerson reports whether a name is the person's.
func (q *question) isPerson(name string) bool {
	return q.karl.Person != "" && strings.EqualFold(name, q.karl.Person)
}

// both refuses the person's name when an agent has it too, rather than
// choose between them.
func (q *question) both(name string, agents []string) error {
	same := func(a string) bool { return strings.EqualFold(a, name) }
	if !slices.ContainsFunc(agents, same) {
		return nil
	}
	return refuse(`%q is the person and an agent: by:"person" for the `+
		`person, a session id in who for the agent`, label(name, 30))
}

// whose reads by, which is "person", "agent" or the person's name.
func (q *question) whose(ctx context.Context) error {
	switch by := q.req.By; {
	case by == "":
	case by == "agent":
		q.span.Said = agentSaid
	case by == "person":
		q.span.Said = personSaid
	case q.isPerson(by):
		named, err := q.karl.Store.Names(ctx)
		if err != nil {
			return err
		}
		q.span.Said = personSaid
		return q.both(by, nameList(named))
	default:
		return refuse(`by is "person" or "agent"`)
	}
	return nil
}

// person takes the person's name in who to mean their words.
func (q *question) asPerson(asked string, names []string) error {
	if err := q.both(asked, names); err != nil {
		return err
	}
	if q.req.By == "agent" {
		return refuse(`%q in who is the person: drop by`,
			label(asked, 30))
	}
	q.span.Said = personSaid
	return nil
}

// from is who a turn is from, as its holder has it.
func (q *question) from(s store.Stored) stream.Speaker {
	h := q.holder(s)
	sub := h.Session.About.GetParentSession() != ""
	return stream.Sent(stream.Said(s.Event), sub)
}

// speaker says who an event is from and, when that is not the session's own
// agent, to whom: a session's name is its agent's.
func (q *question) speaker(s store.Stored) string {
	name := who(q.holder(s))
	switch {
	case s.Event.HasCall():
		return name + " " + label(s.Event.GetCall().GetTool(), toolMost)
	case s.Event.HasResult():
		return name + " result"
	}
	switch q.from(s) {
	case stream.Person:
		return q.person() + " to " + name
	case stream.Summary:
		return name + "'s summary"
	case stream.Harness:
		return harnessWord(s.Event) + " to " + name
	case stream.Unknown:
		return "unknown to " + name
	case stream.System:
		return "system to " + name
	case stream.Agent:
		if s.Event.GetTurn().GetRole() !=
			vulturev1.Role_ROLE_ASSISTANT {
			return "agent to " + name
		}
	}
	return name
}

// harnessWord tells a turn the harness marks as meta from the rest of its.
func harnessWord(e *vulturev1.Event) string {
	if e.GetTurn().GetKind() == vulturev1.TurnKind_TURN_KIND_META {
		return "meta"
	}
	return "harness"
}

// sortOfTurn says whose a turn is and how it came, on a pull's header.
func (q *question) sortOfTurn(s store.Stored) string {
	how := "sent"
	if kind := s.Event.GetTurn().GetKind(); kind != 0 {
		how = strings.ToLower(
			strings.TrimPrefix(kind.String(), "TURN_KIND_"))
	}
	switch q.from(s) {
	case stream.Person:
		return q.person() + " " + how
	case stream.Summary:
		return "summary"
	case stream.Harness:
		if how == "harness" || how == "meta" {
			return how
		}
		return "harness " + how
	case stream.Unknown:
		return "unknown " + how
	case stream.System:
		return "system " + how
	}
	return "agent " + how
}

// unsigned says how many more match whose sender is not known, when a
// person's words were asked for.
func (q *question) unsigned(n int) []string {
	if n == 0 {
		return nil
	}
	drop := `"by"`
	if q.req.By == "" {
		drop = `"who"`
	}
	return []string{fmt.Sprintf("%s from an unknown sender: drop %s",
		plural(n, "match", "matches"), drop)}
}
