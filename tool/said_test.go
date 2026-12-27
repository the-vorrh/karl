// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/tool/toolmock"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// kinded is a turn of a role and kind, or of neither.
func kinded(
	role vulturev1.Role, kind vulturev1.TurnKind, text string,
) *vulturev1.Event {
	t := &vulturev1.Turn{}
	if role != 0 {
		t.SetRole(role)
	}
	if kind != 0 {
		t.SetKind(kind)
	}
	t.SetTexts([]string{text})
	e := &vulturev1.Event{}
	e.SetTurn(t)
	return e
}

// The role and kinds the made turns use.
const (
	userRole = vulturev1.Role_ROLE_USER
	typed    = vulturev1.TurnKind_TURN_KIND_TYPED
)

// every turn of a session ada runs, and how its line and its pull header
// name it.
var headings = []struct {
	event        *vulturev1.Event
	line, header string
}{
	{kinded(userRole, typed, "one"), "quill to ada", "quill typed"},
	{kinded(userRole, vulturev1.TurnKind_TURN_KIND_SUMMARY, "two"),
		"ada's summary", "summary"},
	{kinded(userRole, vulturev1.TurnKind_TURN_KIND_HARNESS, "three"),
		"harness to ada", "harness"},
	{kinded(userRole, vulturev1.TurnKind_TURN_KIND_META, "four"),
		"meta to ada", "meta"},
	{kinded(0, 0, "five"), "quill to ada", "quill sent"},
	{kinded(0, 0, "<agent-message>six"), "agent to ada", "agent sent"},
	{kinded(0, 0, "<task-notification>seven"), "harness to ada",
		"harness sent"},
	{kinded(0, 0, "<made>eight"), "unknown to ada", "unknown sent"},
	{kinded(vulturev1.Role_ROLE_SYSTEM, 0, "nine"), "system to ada",
		"system sent"},
	{said("ten"), "ada", "agent plain"},
}

// TestHeadings names who each turn is from, on a line and on a pull.
//
//	tests: question.speaker, question.sortOfTurn, question.from
//	behaviour: a turn is headed by who it is from, the same everywhere
//	ft:id=karl.tool.said.headings
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestHeadings(t *testing.T) {
	t.Parallel()
	for _, c := range headings {
		m, k := mocked(t)
		k.Person = "quill"
		s := &shelf{}
		e := s.put("ada", "a", c.event)
		m.finds(answer(line(e)))
		m.over(s)
		want(t, ask(t, k, `{"find":"x"}`), findMost,
			" "+c.line+" «")
		want(t, ask(t, k, `{"pull":"`+short(e)+`"}`), pullMost,
			" ada "+c.header+" · ")
	}
}

// TestPersonAsked takes by and who with the person's name to mean their
// words, and by agent to mean agents' and their summaries.
//
//	tests: question.whose, question.asPerson, question.unsigned
//	behaviour: by and who choose by who spoke, and count unknown senders
//	ft:id=karl.tool.said.person
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPersonRefused
//	added: 2026-12-23
func TestPersonAsked(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	k.Person = "quill"
	var asked []stream.Span
	any := gomock.Any()
	one := answer(line((&shelf{}).put("ada", "a", said("x"))))
	one.Unsigned = 3
	m.recall.EXPECT().Find(any, any, any, any).AnyTimes().DoAndReturn(
		func(_ context.Context, _ string, span stream.Span, _ int) (
			recall.Answer, error) {
			asked = append(asked, span)
			return one, nil
		})
	for request, note := range map[string]string{
		`{"find":"x","by":"person"}`: `drop "by"`,
		`{"find":"x","by":"Quill"}`:  `drop "by"`,
		`{"who":["quill"]}`:          `drop "who"`,
		`{"who":["quill","bo"]}`:     `drop "who"`,
	} {
		want(t, ask(t, k, request), findMost,
			"3 matches from an unknown sender: "+note, "!is a name")
		last := asked[len(asked)-1]
		if !slices.Equal(last.Said, personSaid) {
			t.Errorf("%s asked %+v", request, last)
		}
	}
	ask(t, k, `{"find":"x","by":"agent"}`)
	ask(t, k, `{"who":["quill","bo"]}`)
	if n := len(asked); !slices.Equal(asked[n-2].Said, agentSaid) ||
		len(asked[n-1].Who) != 1 || asked[n-1].Who[0].Name != "bo" {
		t.Errorf("asked %+v", asked[n-2:])
	}
}

// TestPersonRefused refuses the person's name when an agent has it, a
// person's name asked of agents, and a by that names no one.
//
//	tests: question.both, question.whose, question.asPerson
//	behaviour: says why rather than choosing between a person and an agent
//	anti-test of: TestPersonAsked
//	ft:id=karl.tool.said.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPersonRefused(t *testing.T) {
	t.Parallel()
	_, k := mocked(t)
	k.Person = "Ada"
	for request, why := range map[string]string{
		`{"find":"x","by":"ada"}`: `is the person and an agent`,
		`{"who":["ADA"]}`:         `is the person and an agent`,
		`{"find":"x","by":"dax"}`: `by is "person" or "agent"`,
	} {
		want(t, ask(t, k, request), helpMost, why)
	}
	k.Person = "quill"
	want(t, ask(t, k, `{"find":"x","by":"agent","who":["quill"]}`),
		helpMost, `"quill" in who is the person: drop by`)
	c := gomock.NewController(t)
	broken := toolmock.NewMockStore(c)
	broken.EXPECT().Names(gomock.Any()).Return(nil, errDown)
	want(t, ask(t, Karl{Store: broken, Person: "quill"},
		`{"find":"x","by":"quill"}`), helpMost, "karl failed: made up")
}

// TestPersonHinted offers the person's name among a find's words as who,
// and by person nearby dates as months.
//
//	tests: question.candidates, question.nothing
//	behaviour: the person is offered by name, and dates are by month
//	ft:id=karl.tool.said.hinted
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestPersonHinted(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	k.Person = "quill"
	k.Recall = known{Recall: m.recall, names: []string{"bo"}}
	any := gomock.Any()
	months := recall.Answer{Tally: store.Tally{Months: []store.Count{
		{Value: "2031-01", N: 2}}}}
	m.recall.EXPECT().Find(any, any, any, 0).AnyTimes().Return(months, nil)
	m.recall.EXPECT().Find(any, any, any, listed).AnyTimes().
		Return(recall.Answer{}, nil)
	want(t, ask(t, k, `{"find":"what quill and bo said"}`), helpMost,
		`quill, bo are names: {"who":["quill","bo"]}`)
	want(t, ask(t, k, `{"by":"person","from":"2031-02"}`), helpMost,
		"none then. matches in 2031-01")
}
