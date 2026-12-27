// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// mid is a message delivered mid-task: a turn with no role or kind.
func mid(text string) *vulturev1.Event {
	t := &vulturev1.Turn{}
	t.SetTexts([]string{text})
	e := &vulturev1.Event{}
	e.SetTurn(t)
	return e
}

// talk is a session with every speaker in it, its subagent, and another
// session, each event a moment of its own.
func talk(t *testing.T) *karl {
	k := real(t)
	summary := of(vulturev1.TurnKind_TURN_KIND_SUMMARY, "otter summed up")
	agent := of(vulturev1.TurnKind_TURN_KIND_PLAIN, "otter answered")
	agent.GetTurn().SetRole(vulturev1.Role_ROLE_ASSISTANT)
	k.put(t, session("a", ""), line("typed", 100, turn("otter typed")),
		line("sum", 200, summary), line("says", 300, agent),
		line("mid", 400, mid("otter sent mid-task")),
		line("task", 500, mid("<task-notification> otter done")),
		line("tag", 600, mid("<made> otter from somewhere")))
	k.put(t, session("s", "a"), line("sub", 700, mid("otter run it")))
	other := session("x", "")
	k.put(t, other, line("x1", 800, mid("[made] otter from a program")))
	return k
}

// Who may be asked for.
var (
	people = []stream.Speaker{stream.Person}
	agents = []stream.Speaker{stream.Agent, stream.Summary}
)

// TestSaidBy finds words, and the latest of them, by who said them.
//
//	tests: Recall.Find, Recall.lastSaid, party.sent, Recall.unsigned
//	behaviour: a span takes a speaker's words and counts those unknown
//	ft:id=karl.recall.said.by
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSaidBy(t *testing.T) {
	t.Parallel()
	k := talk(t)
	mine := []string{"otter sent mid-task", "otter typed"}
	theirs := []string{"otter answered", "otter run it", "otter summed up"}
	for _, c := range []struct {
		span     stream.Span
		words    []string
		unsigned int
	}{
		{stream.Span{Said: people}, mine, 2},
		{stream.Span{Said: people, Subs: true}, mine, 2},
		{stream.Span{Said: agents, Subs: true}, theirs, 0},
		{stream.Span{Said: []stream.Speaker{stream.Harness}},
			[]string{"<task-notification> otter done"}, 0},
		{stream.Span{Said: []stream.Speaker{stream.Unknown}},
			[]string{"<made> otter from somewhere",
				"[made] otter from a program"},
			0},
	} {
		for _, query := range []string{"otter", ""} {
			a := asked(t, k.recall, query, c.span, 9)
			if got := texts(a); !slices.Equal(got, c.words) ||
				a.Total != len(c.words) || a.Unsigned != c.unsigned {
				t.Errorf("%q %+v: %q, %d and %d unsigned",
					query, c.span.Said, got, a.Total, a.Unsigned)
			}
		}
	}
}

// TestSaidLatest gives the newest of a speaker's words, the rest counted by
// who and month, from what was saved.
//
//	tests: Recall.lastSaid, Recall.newestOf
//	behaviour: the newest moments, with a tally when there are more
//	ft:id=karl.recall.said.latest
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSaidBy
//	added: 2026-12-23
func TestSaidLatest(t *testing.T) {
	t.Parallel()
	k := talk(t)
	k.recall = opened(t, k.store, k.path)
	span := stream.Span{Said: agents, Subs: true}
	a := asked(t, k.recall, "", span, 2)
	got := []string{said(a.Found[0]), said(a.Found[1])}
	if !slices.Equal(got, []string{"otter run it", "otter answered"}) ||
		a.Total != 3 || len(a.Tally.Months) != 1 || len(a.Found) != 2 {
		t.Errorf("%q of %d, %+v", got, a.Total, a.Tally)
	}
	// With no lines wanted, the matches are still counted.
	a = asked(t, k.recall, "", span, 0)
	if len(a.Found) != 0 || a.Total != 3 || len(a.Tally.Months) != 1 {
		t.Errorf("%d lines of %d, %+v", len(a.Found), a.Total, a.Tally)
	}
}

// TestSaidLatestDamaged asks for the latest of a speaker's words when one
// cannot be read, and when the store fails.
//
//	tests: Recall.lastSaid, Recall.singly
//	behaviour: passes over what is damaged, and fails when the store does
//	ft:id=karl.recall.said.latest_damaged
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSaidBy
//	added: 2026-12-23
func TestSaidLatestDamaged(t *testing.T) {
	t.Parallel()
	k := talk(t)
	spoil := &past{t: t, url: k.url}
	spoil.spoil("x")
	span := stream.Span{Said: []stream.Speaker{stream.Unknown}}
	a := asked(t, k.recall, "", span, 9)
	if got := texts(a); !slices.Equal(got,
		[]string{"<made> otter from somewhere"}) {
		t.Errorf("%q", got)
	}
	k.recall.store = failing(t, k.store, "get", 1)
	_, err := k.recall.Find(context.Background(), "", span, 9)
	if !errors.Is(err, errDown) {
		t.Error(err)
	}
	k.recall.store = failing(t, k.store, "one", 1)
	_, err = k.recall.Find(context.Background(), "", span, 9)
	if !errors.Is(err, errDown) && !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
}
