// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// by is a span of one name.
func by(name string) stream.Span {
	return stream.Span{Who: []stream.Who{{Name: name}}}
}

// names are what the store says sessions are called.
func names(t *testing.T, w *world) []string {
	t.Helper()
	named, err := w.store.Names(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range named {
		got = append(got, n.Name)
	}
	return got
}

// sessionsOf are the sessions that what was found is in.
func sessionsOf(a recall.Answer) map[string]bool {
	got := map[string]bool{}
	for _, f := range a.Found {
		got[f.Session] = true
	}
	return got
}

// TestNamesCrossSessions looks for a common word said by each name.
//
//	tests: Recall.Find, Store.Names
//	behaviour: a span of one name takes in that agent's every session
//	ft:id=karl.trial.names_cross
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestNamesCrossSessions(t *testing.T) {
	t.Parallel()
	w := shared(t)
	all := names(t, w)
	if len(all) != w.made.Plan().Names {
		t.Fatal(all)
	}
	for _, name := range all {
		if got := sessionsOf(find(t, w.recall, "meets", by(name))); len(got) < 2 {
			t.Errorf("%s is in %v", name, got)
		}
	}
}

// TestFormerName looks for what a renamed agent was called before.
//
//	tests: Recall.Find, Store.Names
//	behaviour: a name an agent has given up takes in nothing
//	anti-test of: TestNamesCrossSessions
//	ft:id=karl.trial.former_name
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestFormerName(t *testing.T) {
	t.Parallel()
	w := shared(t)
	const former = "Pipkin"
	if slices.Contains(names(t, w), former) {
		t.Fatal("the former name still stands")
	}
	if got := find(t, w.recall, "meets", by(former)); got.Total != 0 {
		t.Fatal(got.Total)
	}
}

// helpers are the questions about what a subagent found.
func helpers(m *generate.Made) []generate.Question {
	other := func(q generate.Question) bool { return q.Kind != "helper" }
	return slices.DeleteFunc(m.Questions(), other)
}

// underParent says whether every holder of a line is a subagent.
func underParent(f recall.Found) bool {
	return !slices.ContainsFunc(f.Held, func(h store.Held) bool {
		return h.Session.About.GetParentSession() == ""
	})
}

// TestSubagentsOut asks what only subagents said, without asking for them.
//
//	tests: Recall.Find
//	behaviour: a span that does not ask for subagents gives nothing of theirs
//	ft:id=karl.trial.subagents_out
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestSubagentsOut(t *testing.T) {
	t.Parallel()
	w := shared(t)
	for _, q := range helpers(w.made) {
		span := q.Span
		span.Subs = false
		got := find(t, w.recall, terms(q), span)
		if best := rank(refs(got), q.Answers); best < len(got.Found) {
			t.Errorf("%q gave the helper's answer", q.Words)
		}
	}
	all := find(t, w.recall, "meets", stream.Span{})
	if len(all.Found) == 0 || slices.ContainsFunc(all.Found, underParent) {
		t.Fatal("a subagent's line in a forum")
	}
}

// TestSubagentsWhenAsked asks what subagents said, and for them.
//
//	tests: Recall.Find
//	behaviour: a span that asks for subagents gives their words
//	anti-test of: TestSubagentsOut
//	ft:id=karl.trial.subagents_in
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestSubagentsWhenAsked(t *testing.T) {
	t.Parallel()
	w := shared(t)
	for _, q := range helpers(w.made) {
		got := find(t, w.recall, terms(q), q.Span)
		if best := rank(refs(got), q.Answers); best == len(got.Found) {
			t.Errorf("%q: no answer", q.Words)
		}
	}
	all := find(t, w.recall, "meets", stream.Span{Subs: true})
	if !slices.ContainsFunc(all.Found, underParent) {
		t.Fatal("no subagent's line when asked for")
	}
}

// forked is the fork, what it was forked from, and the longest turn they
// share.
func forked(t *testing.T, w *world) (both []stream.Who, shared stream.Item) {
	t.Helper()
	of := func(s stream.Source) bool { return s.Session.About.HasForkedFrom() }
	fork := w.sources[slices.IndexFunc(w.sources, of)]
	id := fork.Session.About.GetForkedFrom()
	from := w.sources[slices.IndexFunc(w.sources, func(s stream.Source) bool {
		return s.Session.About.GetId() == id
	})]
	theirs := map[string]bool{}
	for item := range from.Items {
		theirs[item.Key] = true
	}
	for item := range fork.Items {
		text := strings.Join(item.Event.GetTurn().GetTexts(), " ")
		long := len(strings.Join(shared.Event.GetTurn().GetTexts(), " "))
		if theirs[item.Key] && len(text) > long {
			shared = item
		}
	}
	return []stream.Who{{Session: fork.Session.Key},
		{Session: from.Session.Key}}, shared
}

// times is how often an event is among what was found.
func times(a recall.Answer, key string) (n int) {
	for _, ref := range refs(a) {
		if ref == refOf(key) {
			n++
		}
	}
	return n
}

// TestForkOnce finds an event that two sessions hold.
//
//	tests: collect.Run, Recall.Find, Store.Span
//	behaviour: an event a fork shares is given once, however it is asked for
//	ft:id=karl.trial.fork_once
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestForkOnce(t *testing.T) {
	t.Parallel()
	w := shared(t)
	both, shared := forked(t, w)
	quoted := `"` + shared.Event.GetTurn().GetTexts()[0] + `"`
	for _, who := range [][]stream.Who{nil, both, both[:1], both[1:]} {
		got := find(t, w.recall, quoted, stream.Span{Who: who})
		if times(got, shared.Key) != 1 || got.Total != 1 {
			t.Errorf("%v: %d of %d", who, times(got, shared.Key), got.Total)
		}
	}
	stored, err := w.store.Span(context.Background(),
		stream.Span{Who: both}, every)
	n := 0
	for _, e := range stored {
		if e.Ref == refOf(shared.Key) {
			n++
		}
	}
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// TestCopiesCounted finds a paste that was made twice and is no fork.
//
//	tests: collect.Run, Recall.Find
//	behaviour: two events with the same words are both counted
//	anti-test of: TestForkOnce
//	ft:id=karl.trial.copies_counted
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestCopiesCounted(t *testing.T) {
	t.Parallel()
	w := shared(t)
	for _, q := range w.made.Questions() {
		if q.Kind != "paste" {
			continue
		}
		got := find(t, w.recall, `"`+q.Says[0]+`"`, q.Span)
		if got.Total != 2 || len(got.Found) != 1 || got.Found[0].Repeats != 1 {
			t.Errorf("%q: %d matched in %d lines",
				q.Says[0], got.Total, len(got.Found))
		}
	}
}
