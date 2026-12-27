// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package mail_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/mail"
	"pgregory.net/rapid"
)

// TestAgent reads what an agent said.
//
//	tests: Agent, addressed, fenced, Named
//	behaviour: a mark that begins a line outside a fence begins a message
//	ft:id=karl.mail.agent
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestAgent(t *testing.T) {
	t.Parallel()
	one := []mail.Letter{{To: "otter", Text: "the tide is in"}}
	for name, c := range map[string]struct {
		text string
		want []mail.Letter
	}{
		"alone":       {"$km$otter$the tide is in", one},
		"after words": {"done.\n\n$km$otter$the tide is in\n", one},
		"windows":     {"done.\r\n$km$otter$the tide is in\r\n", one},
		"over lines": {"$km$all$one\ntwo\n\nthree",
			[]mail.Letter{{To: "all", Text: "one\ntwo"}}},
		"two": {"$km$otter$one\n$km$kelp-bed$two", []mail.Letter{
			{To: "otter", Text: "one"}, {To: "kelp-bed", Text: "two"}}},
		"a dollar in it": {"$km$otter$it costs $5$", []mail.Letter{
			{To: "otter", Text: "it costs $5$"}}},
		"ended by a fence": {"$km$otter$the tide is in\n```\ncode\n```",
			one},
		"after a fence": {"```\ncode\n```\n$km$otter$the tide is in",
			one},
		"within a line":  {"write $km$otter$words to send", nil},
		"quoted":         {"> $km$otter$the tide is in", nil},
		"as code":        {"`$km$otter$the tide is in`", nil},
		"fenced":         {"```\n$km$otter$the tide is in\n```", nil},
		"fenced longer":  {"````\n```\n$km$otter$no\n```\n````", nil},
		"fence unended":  {"~~~ text\n$km$otter$the tide is in", nil},
		"indented":       {"    $km$otter$the tide is in", nil},
		"no name":        {"$km$$the tide is in", nil},
		"no end":         {"$km$otter the tide is in", nil},
		"a sentence":     {"$km$otter and kelp$the tide", nil},
		"no words":       {"$km$otter$  \n\nwords", []mail.Letter{{To: "otter"}}},
		"a topic with #": {"$km$#otter$the tide is in", one},
		"leaving":        {"$km$-#otter$", []mail.Letter{{To: "otter", Leaves: true}}},
		"long name": {"$km$" + strings.Repeat("o", 65) + "$words",
			nil},
	} {
		if got := mail.Agent(c.text); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// TestPerson reads what a person typed.
//
//	tests: Person
//	behaviour: a person's message has to begin what they typed
//	ft:id=karl.mail.person
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-26
func TestPerson(t *testing.T) {
	t.Parallel()
	got := mail.Person("\n$km$all$the tide is in\n")
	if want := []mail.Letter{{To: "all", Text: "the tide is in"}}; !slices.
		Equal(got, want) {
		t.Errorf("typed: %+v", got)
	}
	pasted := "look at this:\n\n$km$otter$the tide is in"
	if got := mail.Person(pasted); got != nil {
		t.Errorf("pasted: %+v", got)
	}
}

// TestPropertyShownIsNotSent holds that a message given back in quotation
// marks, as karl gives it, is not read as another.
//
//	tests: Agent
//	behaviour: whatever a message says, quoting it on a line sends nothing
//	anti-test of: TestAgent
//	ft:id=karl.mail.prop.shown
//	ft:role=property
//	ft:inputs=generated
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-26
func TestPropertyShownIsNotSent(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		words := rapid.StringMatching(`[a-z$km \n]{1,40}`)
		sent := mail.Agent("$km$otter$x" + words.Draw(t, "words"))
		for _, one := range sent {
			line := strings.Join(strings.Fields(one.Text), " ")
			if got := mail.Agent("#1 ada «" + line + "»"); got != nil {
				t.Fatalf("%q sent %+v", one.Text, got)
			}
		}
	})
}
