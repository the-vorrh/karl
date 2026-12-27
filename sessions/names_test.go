// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"bytes"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/generate"
)

// The kinds of name a session can be given.
const (
	ofAgent   = vulturev1.NameKind_NAME_KIND_AGENT
	bySomeone = vulturev1.NameKind_NAME_KIND_CUSTOM_TITLE
	byHarness = vulturev1.NameKind_NAME_KIND_AI_TITLE
)

// named is a name set on a line.
func named(line int64, kind vulturev1.NameKind,
	text string) *vulturev1.Event {
	cite := new(vulturev1.Cite)
	cite.SetLine(line)
	name := new(vulturev1.Name)
	name.SetCite(cite)
	name.SetKind(kind)
	name.SetText(text)
	event := new(vulturev1.Event)
	event.SetName(name)
	return event
}

// texts are the names among items.
func texts(items []stream.Item) []string {
	var made []string
	for _, each := range items {
		if each.Event.HasName() {
			made = append(made, each.Event.GetName().GetText())
		}
	}
	return made
}

// standing are names in the order given, and whether each changes what
// stands of its kind.
var standing = []struct {
	event *vulturev1.Event
	given bool
}{
	{named(1, byHarness, "made"), true},
	{named(2, byHarness, "made"), false},
	{named(3, bySomeone, "mine"), true},
	{named(4, byHarness, "later"), true},
	{named(5, ofAgent, "first"), true},
	{named(5, ofAgent, "role"), false},
	{named(6, ofAgent, "first"), false},
	{named(6, ofAgent, "role"), false},
	{named(7, ofAgent, "second"), true},
	{named(8, ofAgent, "first"), true},
}

// TestANameIsGivenWhenItChangesWhatStands checks each kind on its own, and
// that a role beside a nickname is not the name.
//
//	tests: chooser.take
//	behaviour: gives a name only when it changes what stands
//	ft:id=karl.sessions.names.a_name_is_given_when_it_changes_what_stands
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestANameIsGivenWhenItChangesWhatStands(t *testing.T) {
	t.Parallel()
	to := newChooser(codex, "made-up")
	for at, each := range standing {
		if got := len(to.take(fed{of: each.event})) == 1; got != each.given {
			t.Errorf("name %d given %v", at, got)
		}
	}
}

// nicknamed adds a nickname to a generated rollout's session_meta.
func nicknamed(body []byte, name string) []byte {
	return bytes.Replace(body, []byte(`"cwd":`),
		[]byte(`"agent_nickname":"`+name+`","cwd":`), 1)
}

// TestABorrowedNameIsNotGiven reads a rollout that repeats the session_meta
// of another thread after its own.
//
//	tests: Source
//	behaviour: leaves out names a rollout repeats from another thread
//	anti-test of: TestANameIsGivenWhenItChangesWhatStands
//	ft:id=karl.sessions.names.a_borrowed_name_is_not_given
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestABorrowedNameIsNotGiven(t *testing.T) {
	t.Parallel()
	other := generate.SessionID(seed + 1)
	from := transcript{name: "prose", codex: true}
	words := generate.Plain(seed)
	body := nicknamed(from.render(t, sessionID, words), "own")
	theirs := nicknamed(from.render(t, other, words), "theirs")
	first, _, _ := bytes.Cut(theirs, []byte("\n"))
	body = append(append(body, first...), '\n')
	got := texts(from.open(t, sessionID, body).items(t))
	if !slices.Equal(got, []string{"own"}) {
		t.Errorf("got %q", got)
	}
}
