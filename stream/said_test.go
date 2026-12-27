// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package stream

import (
	"testing"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// turned is a turn of a role and kind with these words.
func turned(
	role vulturev1.Role, kind vulturev1.TurnKind, text string,
) *vulturev1.Event {
	turn := &vulturev1.Turn{}
	if role != vulturev1.Role_ROLE_UNSPECIFIED {
		turn.SetRole(role)
	}
	if kind != vulturev1.TurnKind_TURN_KIND_UNSPECIFIED {
		turn.SetKind(kind)
	}
	if text != "" {
		turn.SetTexts([]string{text})
	}
	e := &vulturev1.Event{}
	e.SetTurn(turn)
	return e
}

// The roles and kinds the tests use.
const (
	user      = vulturev1.Role_ROLE_USER
	noRole    = vulturev1.Role_ROLE_UNSPECIFIED
	noKind    = vulturev1.TurnKind_TURN_KIND_UNSPECIFIED
	assistant = vulturev1.Role_ROLE_ASSISTANT
)

// TestSaid reads who turns are from by their role and kind.
//
//	tests: Said, userSide
//	behaviour: a user's turn is a person's only when its kind is one
//	ft:id=karl.stream.said.said
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSaid(t *testing.T) {
	t.Parallel()
	kind := func(k vulturev1.TurnKind) *vulturev1.Event {
		return turned(user, k, "made up")
	}
	for e, want := range map[*vulturev1.Event]Speaker{
		kind(vulturev1.TurnKind_TURN_KIND_TYPED):                Person,
		kind(vulturev1.TurnKind_TURN_KIND_PLAIN):                Person,
		kind(vulturev1.TurnKind_TURN_KIND_SUMMARY):              Summary,
		kind(vulturev1.TurnKind_TURN_KIND_HARNESS):              Harness,
		kind(vulturev1.TurnKind_TURN_KIND_META):                 Harness,
		kind(vulturev1.TurnKind_TURN_KIND_TOOL_RESULT):          Harness,
		kind(vulturev1.TurnKind_TURN_KIND_PRESERVED_COPY):       Harness,
		kind(vulturev1.TurnKind_TURN_KIND_SIDECHAIN):            Agent,
		turned(assistant, noKind, "made up"):                    Agent,
		turned(vulturev1.Role_ROLE_SYSTEM, noKind, "x"):         System,
		turned(noRole, noKind, "made up"):                       Delivered,
		turned(noRole, vulturev1.TurnKind_TURN_KIND_PLAIN, "x"): Unknown,
		{}: NoSpeaker,
	} {
		if got := Said(e); got != want {
			t.Errorf("%v: %d, want %d", e, got, want)
		}
	}
}

// mid are messages delivered mid-task, and who each is read as from. The
// last group are read wrongly: nothing in them tells.
var mid = map[string]Speaker{
	"please count the crates":                      Delivered,
	"  <task-notification>\n<task-id>7</task-id>":  Harness,
	"[SYSTEM NOTIFICATION - NOT USER INPUT]":       Harness,
	"<system-reminder>wind the clock":              Harness,
	"<command-name>/made</command-name>":           Harness,
	"[Request interrupted by user]":                Harness,
	`<agent-message from="made-1">done`:            Agent,
	`<teammate-message teammate_id="made-2">done`:  Agent,
	`<cross-session-message from="made-3">done`:    Agent,
	"Another Claude session sent a message: hello": Agent,
	"<notice>from a program not known</notice>":    Unknown,
	"[made-program] the kettle is on":              Unknown,
	"":                                             Unknown,
	// Fooled: a person who pastes what a program writes, or starts with a
	// bracket, and a program that writes with no opening of its own.
	"<task-notification> is what it printed, why?": Harness,
	"[draft] count the crates again":               Unknown,
	"Build finished with no errors.":               Delivered,
}

// TestDelivered reads mid-task messages by how they open.
//
//	tests: delivered, Said
//	behaviour: a fixed opening names the sender; markup not known does not
//	ft:id=karl.stream.said.delivered
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestDelivered(t *testing.T) {
	t.Parallel()
	for text, want := range mid {
		got := Said(turned(noRole, noKind, text))
		if got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}

// TestSent settles a delivered message by its session, and leaves the rest
// as they were.
//
//	tests: Sent
//	behaviour: a subagent's is its agent's, and any other's the person's
//	ft:id=karl.stream.said.sent
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		said Speaker
		sub  bool
		want Speaker
	}{
		{Delivered, false, Person},
		{Delivered, true, Agent},
		{Harness, true, Harness},
		{Person, true, Person},
		{Unknown, false, Unknown},
	} {
		if got := Sent(c.said, c.sub); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
}

// BenchmarkSaid is what reading who said a mid-task message costs, which is
// paid once for each event followed.
//
//	tests: Said
//	behaviour: the cost of reading a delivered message's sender
//	ft:id=karl.stream.said.bench
//	ft:role=hot-path
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkSaid(b *testing.B) {
	e := turned(noRole, noKind, "please count the crates again today")
	for b.Loop() {
		if Said(e) != Delivered {
			b.Fatal("read otherwise")
		}
	}
}
