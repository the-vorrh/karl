// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

// TestHelpersSaid checks that matches left out for being subagents' are
// counted, with how to have them, beside lines and in place of them.
//
//	tests: helpers, question.listing, question.nothing
//	behaviour: says how many matches subagents hold, and to add all
//	ft:id=karl.tool.hints.helpers
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestHelpersSaid(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	a := answer(line((&shelf{}).put("ada", "a", said("schema"))))
	a.Helpers = 3
	m.finds(a)
	want(t, ask(t, k, `{"find":"schema"}`), findMost, "«schema»",
		"\n3 matches in subagents left out: add \"all\":true")
	m, k = mocked(t)
	m.finds(recall.Answer{Helpers: 1})
	want(t, ask(t, k, `{"find":"schema"}`), helpMost,
		"none\n1 match in subagents left out: add \"all\":true")
	m, k = mocked(t)
	m.finds(recall.Answer{})
	want(t, ask(t, k, `{"find":"schema"}`), nothingMost, "!subagents")
}

// TestNameMeant checks that a name among the words looked for is offered as
// who, unless it is asked so already or is only part of a word.
//
//	tests: question.meant, apart, holds
//	behaviour: a name searched as text is offered as who
//	ft:id=karl.tool.hints.meant
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestNameMeant(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	m.finds(recall.Answer{})
	plain := ask(t, k, `{"find":"ada"}`)
	k.Recall = known{Recall: m.recall, names: []string{"ada", "bo"}}
	if plain != "none" {
		t.Errorf("with no names known: %q", plain)
	}
	for request, hint := range map[string]string{
		`{"find":"ADA"}`:         `ada is a name: {"who":["ada"]}`,
		`{"find":"what bo did"}`: `bo is a name: {"who":["bo"]}`,
		`{"find":"bo and ada"}`: `ada, bo are names: ` +
			`{"who":["ada","bo"]}`,
		`{"find":"ada bo","who":["bo"]}`: `ada is a name: ` +
			`{"who":["ada"]}`,
		`{"find":"adamant bone"}`:   "",
		`{"find":"x","who":["bo"]}`: "",
	} {
		got := ask(t, k, request)
		if hint == "" && got != "none" ||
			hint != "" && got != "none\n"+hint {
			t.Errorf("%s: %q", request, got)
		}
	}
}

// known is a recall that knows what its sessions are called.
type known struct {
	Recall
	names []string
}

// Called are the names.
func (k known) Called() []string { return k.names }

// TestPullBare checks that pull takes a cite without its # and a session's
// id without its platform.
//
//	tests: parsePull, citeless, pulling.session, pulling.gather
//	behaviour: a cite or an id as agents write them is what they mean
//	ft:id=karl.tool.hints.pull_bare
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPullBare(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	e := s.put("ada", "a1", said("the sound one"))
	m.over(s)
	m.knows("0123456789ab", "claude:a1")
	for _, pull := range []string{
		strings.TrimPrefix(short(e), "#"), e.Ref,
		strings.TrimPrefix(short(e), "#") + "+4", "a1", "0123456789ab",
	} {
		got := ask(t, k, `{"pull":"`+pull+`"}`)
		want(t, got, pullMost, "sound one", "claude:a1")
	}
}

// TestPullAmbiguous asks by an id two sessions have, one none has, and a
// cite nothing answers to.
//
//	tests: pulling.session, question.identified
//	behaviour: says which sessions have an id, or that nothing is there
//	anti-test of: TestPullBare
//	ft:id=karl.tool.hints.pull_ambiguous
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPullAmbiguous(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	any := gomock.Any()
	m.store.EXPECT().Span(any, any, any).AnyTimes().DoAndReturn(
		func(context.Context, stream.Span, int) ([]store.Stored, error) {
			return nil, nil
		})
	m.store.EXPECT().Refs(any, any, any).AnyTimes().Return(nil, nil)
	m.ids["z"] = []store.Identity{
		{Key: "claude:1", Platform: "claude", Native: "z"},
		{Key: "codex:2", Platform: "codex", Native: "z"}}
	want(t, ask(t, k, `{"pull":"z"}`), helpMost,
		`more than one session is "z", so ask for one: claude:z, codex:z`)
	for _, pull := range []string{"nobody", "0123456789abcdef"} {
		want(t, ask(t, k, `{"pull":"`+pull+`"}`), helpMost,
			`nothing at "`+pull+`"`)
	}
}
