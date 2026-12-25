// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"slices"
	"testing"
)

// sameSize makes a compacted transcript that ends with two messages of one
// sender, time and length.
func sameSize(first, second string) []byte {
	return []byte(spokenLine("made-up-start", 1, "start") +
		made("system", "made-up-fold", 2,
			`"subtype":"compact_boundary"`) +
		spokenLine("made-up-one", 3, first) +
		spokenLine("made-up-two", 3, second))
}

// heardIn is the words of a transcript's turns, in order.
func heardIn(t *testing.T, body []byte) []string {
	t.Helper()
	var words []string
	for _, turn := range turns(claudeSession(t, body).items(t)) {
		words = append(words, turn.Event.GetTurn().GetTexts()...)
	}
	return words
}

// TestMessagesAlikeInSizeAndTimeAreBothKept is what vulture v0.2.0 got
// wrong: the second was taken for a copy of the first, and lost.
//
//	tests: Source
//	behaviour: keeps different messages of one sender, time and length
//	ft:id=karl.sessions.alike.both_are_kept
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestMessagesAlikeInSizeAndTimeAreBothKept(t *testing.T) {
	t.Parallel()
	got := heardIn(t, sameSize("ferry", "bread"))
	if !slices.Equal(got, []string{"start", "ferry", "bread"}) {
		t.Errorf("got %q", got)
	}
}

// TestAMessageWrittenAgainIsGivenOnce checks that a real copy still goes.
//
//	tests: Source
//	behaviour: gives a message that a compaction wrote again once
//	anti-test of: TestMessagesAlikeInSizeAndTimeAreBothKept
//	ft:id=karl.sessions.alike.a_copy_is_given_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestAMessageWrittenAgainIsGivenOnce(t *testing.T) {
	t.Parallel()
	got := heardIn(t, sameSize("ferry", "ferry"))
	if !slices.Equal(got, []string{"start", "ferry"}) {
		t.Errorf("got %q", got)
	}
}
