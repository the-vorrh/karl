// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// asked is what a person typed.
func asked(text string) *vulturev1.Event {
	role := vulturev1.Role_ROLE_USER
	kind := vulturev1.TurnKind_TURN_KIND_TYPED
	return vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Role: &role, Kind: &kind, Texts: []string{text},
	}.Build()}.Build()
}

// harbour is a session of three talks: of bread, of a ferry, and of primes.
func harbour() *shelf {
	s := &shelf{}
	for _, pair := range [][2]string{
		{"bake the rye bread", "rye bread wants flour"},
		{"knead the bread", "the rye flour is kneaded"},
		{"when is the ferry", "the harbour ferry leaves at six"},
		{"and from the harbour", "that ferry crosses the harbour"},
		{"list some primes", "two and three are prime numbers"},
		{"more prime numbers", "five is prime, numbers go on"},
	} {
		s.put("ada", "a1", asked(pair[0]))
		s.put("ada", "a1", said(pair[1]))
	}
	return s
}

// timely has the store answer by time from a shelf, as a talk is read.
func (m *mocks) timely(s *shelf) {
	any := gomock.Any()
	m.store.EXPECT().Latest(any, any, any).AnyTimes().DoAndReturn(
		func(_ context.Context, span stream.Span, _ int) (
			[]store.Stored, store.Tally, error) {
			got := slices.DeleteFunc(slices.Clone(s.events),
				func(e store.Stored) bool {
					return e.Time.IsZero() || !e.Time.Before(span.To)
				})
			slices.Reverse(got)
			return got, store.Tally{}, nil
		})
	m.store.EXPECT().Span(any, any, any).AnyTimes().DoAndReturn(
		func(_ context.Context, span stream.Span, _ int) (
			[]store.Stored, error) {
			return slices.DeleteFunc(slices.Clone(s.events),
				func(e store.Stored) bool {
					return e.Time.Before(span.From)
				}), nil
		})
	m.store.EXPECT().Refs(any, any, any).AnyTimes().DoAndReturn(s.refs)
}

// TestTopicGivesATalk asks for the talk a cite is in, and then for wider as
// the answer says to.
//
//	tests: pulling.talk, pulling.turns, exchanges, pulling.extent
//	behaviour: gives a talk's turns and why it stops, and offers wider
//	ft:id=karl.tool.topic.talk
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestTopicGivesATalk(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := harbour()
	m.timely(s)
	cite := short(s.events[5])
	got := ask(t, k, `{"pull":"`+cite+`","topic":1}`)
	want(t, got, pullMost, "a talk of 2 exchanges", "> "+cite,
		"| when is the ferry", "| that ferry crosses", "!bread", "!prime",
		"before it, the words change; after it, the words change",
		`wider: {"pull":"`+cite+`","topic":2}`)
	all := ask(t, k, `{"pull":"`+cite+`","topic":3}`)
	want(t, all, pullMost, "a talk of 6 exchanges", "bread", "prime",
		"before it, the session starts; after it, the session ends", "!wider")
}

// TestTopicGoesOnInParts asks for a talk too long for one part.
//
//	tests: pulling.page, pulling.write, pulling.further
//	behaviour: gives every word once, and says the extent only at first
//	ft:id=karl.tool.topic.parts
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestTopicGoesOnInParts(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	long := strings.Repeat("ferry harbour ", 700)
	s.put("ada", "a1", asked(long))
	s.put("ada", "a1", said(long))
	m.timely(s)
	parts := pulled(t, k, Request{Pull: short(s.events[0]), Topic: 1})
	whole := strings.Join(parts, "\n")
	if n := strings.Count(quotedIn(parts), "ferry"); n != 1400 {
		t.Errorf("%d of the words", n)
	}
	if strings.Count(whole, "a talk of") != 1 ||
		!strings.HasPrefix(parts[0], "a talk of 1 exchange,") {
		t.Errorf("%d parts, the first %q", len(parts), parts[0][:80])
	}
}

// TestTopicRefused asks for talks there are none of, and with the store
// failing.
//
//	tests: check, pulling.talk, pulling.turns, pulling.session
//	behaviour: says in a line what topic goes with, or what went wrong
//	anti-test of: TestTopicGivesATalk
//	ft:id=karl.tool.topic.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestTopicRefused(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	first := s.put("ada", "a1", call("Bash", "{}", "c1"))
	s.put("ada", "a1", asked("hello"))
	s.put("ada", "a1", said("hello"))
	s.events[2].Time = time.Time{}
	m.timely(s)
	m.knows("claude:a1", "claude:a1")
	for request, line := range map[string]string{
		`{"find":"a","topic":1}`:                          "topic goes with pull",
		`{"pull":"#1f","topic":1,"around":2}`:             "topic goes with pull",
		`{"pull":"#1f","topic":-1}`:                       "topic is 1, or more",
		`{"pull":"claude:a1","topic":1}`:                  "not of a session",
		`{"pull":"` + short(first) + `","topic":1}`:       "nobody had spoken",
		`{"pull":"` + short(s.events[2]) + `","topic":1}`: "has no time",
	} {
		want(t, ask(t, k, request), helpMost, line)
	}
	for _, late := range []bool{false, true} {
		down, k := mocked(t)
		any := gomock.Any()
		down.store.EXPECT().Refs(any, any, any).DoAndReturn(s.refs)
		var err error
		if !late {
			err = errDown
		}
		down.store.EXPECT().Latest(any, any, any).
			Return(nil, store.Tally{}, err)
		down.store.EXPECT().Span(any, any, any).AnyTimes().
			Return(nil, errDown)
		got := ask(t, k, `{"pull":"`+short(first)+`","topic":1}`)
		want(t, got, helpMost, "!a talk of")
	}
}
