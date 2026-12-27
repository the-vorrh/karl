// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package show_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/show"
	"github.com/the-vorrh/karl/journal"
)

// jotted are a question, one refused, and a trouble.
var jotted = []journal.Entry{
	{At: base, Message: journal.Asked, Harness: "made-up",
		Session: "abcdef0123456789", Home: "/homes/ada", Took: 1.5,
		Request: json.RawMessage(`{"find":"otter"}`),
		Answer:  "the first line\nthe second \x1b[31mline"},
	{At: base, Message: journal.Asked, Harness: "cli", Reason: "no such day"},
	{At: base, Level: "WARN", Message: "the disk is nearly full",
		Rest: map[string]any{"error": "made up"}},
}

// TestTheJournalIsShown writes all three, briefly and then whole.
//
//	tests: Journal
//	behaviour: says who asked what and what they got, and the answer whole when asked
//	ft:id=karl.internal.show.journal
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAnEmptyJournalIsShown
//	added: 2026-12-24
func TestTheJournalIsShown(t *testing.T) {
	t.Parallel()
	for answers, wants := range map[bool][]string{
		false: {"given 2 lines", "the first line\n"},
		true:  {"  | the first line\n  | the second  [31mline\n"},
	} {
		var b strings.Builder
		err := show.Journal(&b, jotted, 24, answers, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		check(t, b.String(), append(wants,
			"02-03 04:05:06 ada abcdef01 made-up\n",
			`asked {"find":"otter"}`, "refused no such day",
			"karl: the disk is nearly full error=made up")...)
		if strings.Contains(b.String(), "\x1b") {
			t.Errorf("a terminal would obey %q", b.String())
		}
		if strings.Contains(b.String(), "the second") != answers {
			t.Errorf("answers %v gave %q", answers, b.String())
		}
	}
}

// TestAnEmptyJournalIsShown has nothing, and then a line with no time.
//
//	tests: Journal
//	behaviour: says that nothing was written, and dates nothing undated
//	anti-test of: TestTheJournalIsShown
//	ft:id=karl.internal.show.journal_empty
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestAnEmptyJournalIsShown(t *testing.T) {
	t.Parallel()
	var none, undated strings.Builder
	err := show.Journal(&none, nil, 24, false, time.UTC)
	if err != nil || none.String() !=
		"nothing written in the last 24 hours\n" {
		t.Errorf("%q %v", none.String(), err)
	}
	err = show.Journal(&undated, []journal.Entry{{Message: "x"}}, 24, false,
		time.UTC)
	if err != nil || undated.String() != "undated karl: x\n" {
		t.Errorf("%q %v", undated.String(), err)
	}
}
