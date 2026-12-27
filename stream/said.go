package stream

import (
	"strings"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// Speaker is who a turn is from, as karl reads it. The stored event is not
// changed by it.
type Speaker int8

const (
	// NoSpeaker is for what is no turn.
	NoSpeaker Speaker = iota
	// Person is someone who typed or sent it.
	Person
	// Agent is an agent: its own turn, or a message one sent another.
	Agent
	// Harness is the program the agent runs in.
	Harness
	// Summary is the agent's own account of a talk, written as it was
	// compacted.
	Summary
	// System is the system.
	System
	// Unknown is a message to the agent from a sender not known.
	Unknown
	// Delivered is a message given to the agent in the middle of its work,
	// whose sender depends on the session it came to. Sent settles it.
	Delivered
)

// What follows stands in for what vulture does not yet say. A message given
// mid-task has no role, though its attachment in the transcript says where
// it came from, as origin.kind. When vulture gives that, this goes.

// openings are how a message of each sender that writes a fixed one begins.
var openings = map[Speaker][]string{
	Harness: {"<task-notification>", "[SYSTEM NOTIFICATION",
		"<system-reminder", "<local-command", "<command-name>",
		"<command-message>", "<bash-stdout>", "<bash-stderr>",
		"<user-prompt-submit-hook>", "[Request interrupted"},
	Agent: {"<agent-message", "<teammate-message",
		"<cross-session-message",
		"Another Claude session sent a message"},
}

// delivered reads a mid-task message's opening.
func delivered(text string) Speaker {
	text = strings.TrimSpace(text)
	for speaker, starts := range openings {
		for _, start := range starts {
			if strings.HasPrefix(text, start) {
				return speaker
			}
		}
	}
	// What opens like markup is some program's, though which is not known,
	// and a message with no words says nothing of who sent it.
	if text == "" || text[0] == '<' || text[0] == '[' {
		return Unknown
	}
	return Delivered
}

// Said is who a turn is from, going by its role and kind. A turn with
// neither was delivered mid-task, and is read by how it opens.
func Said(e *vulturev1.Event) Speaker {
	if !e.HasTurn() {
		return NoSpeaker
	}
	turn := e.GetTurn()
	switch turn.GetRole() {
	case vulturev1.Role_ROLE_ASSISTANT:
		return Agent
	case vulturev1.Role_ROLE_SYSTEM:
		return System
	case vulturev1.Role_ROLE_USER:
		return userSide(turn.GetKind())
	}
	if turn.GetKind() != vulturev1.TurnKind_TURN_KIND_UNSPECIFIED {
		return Unknown
	}
	return delivered(strings.Join(turn.GetTexts(), "\n"))
}

// userSide is who a turn in the user's role is from, which its kind says.
func userSide(kind vulturev1.TurnKind) Speaker {
	switch kind {
	case vulturev1.TurnKind_TURN_KIND_SUMMARY:
		return Summary
	case vulturev1.TurnKind_TURN_KIND_HARNESS,
		vulturev1.TurnKind_TURN_KIND_META,
		vulturev1.TurnKind_TURN_KIND_TOOL_RESULT,
		vulturev1.TurnKind_TURN_KIND_PRESERVED_COPY:
		return Harness
	case vulturev1.TurnKind_TURN_KIND_SIDECHAIN:
		return Agent
	}
	return Person
}

// Sent settles who a delivered message is from by the session it came to: a
// subagent's is from the agent that runs it, and otherwise, with nothing
// that says it is anyone else's, it is the person's. Only Claude Code's
// reader gives such turns.
func Sent(said Speaker, subagent bool) Speaker {
	switch {
	case said != Delivered:
		return said
	case subagent:
		return Agent
	}
	return Person
}
