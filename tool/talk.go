package tool

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/topic"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// talkReach is how many turns either side of a cite are looked at for the
// talk it is part of.
const talkReach = 300

// talk takes the turns of the talk an event is part of, as far as it stays
// on its subject.
func (p *pulling) talk(ctx context.Context, s store.Stored) error {
	if s.Time.IsZero() {
		return refuse("%s has no time, so no talk", short(s))
	}
	turns, whole, err := p.turns(ctx, s)
	if err != nil {
		return err
	}
	said, starts := exchanges(turns)
	at := -1
	for i, e := range said {
		if !e.From.After(s.Time) {
			at = i
		}
	}
	if at < 0 {
		return refuse("nobody had spoken yet at %s", short(s))
	}
	t := topic.Around(said, at, p.q.req.Topic)
	starts = append(starts, len(turns))
	p.events = turns[starts[t.From]:starts[t.To+1]]
	p.lead = p.extent(said, t, whole)
	return nil
}

// reached says whether what was read goes to a session's start and its end.
type reached struct{ start, end bool }

// turns are what people and agents said around an event in its session, in
// order.
func (p *pulling) turns(
	ctx context.Context, s store.Stored,
) ([]store.Stored, reached, error) {
	span := stream.Span{Kinds: turnKinds(),
		Who: []stream.Who{{Session: p.q.holder(s).Session.Key}}}
	span.To = s.Time
	before, _, err := p.q.karl.Store.Latest(ctx, span, talkReach)
	if err := p.note(err); err != nil {
		return nil, reached{}, err
	}
	slices.Reverse(before)
	span.From, span.To = s.Time, time.Time{}
	after, err := p.q.karl.Store.Span(ctx, span, talkReach)
	if err := p.note(err); err != nil {
		return nil, reached{}, err
	}
	whole := reached{len(before) < talkReach, len(after) < talkReach}
	return slices.DeleteFunc(append(before, after...), unspoken), whole, nil
}

// turnKinds are every kind of turn.
func turnKinds() []stream.Kind {
	var kinds []stream.Kind
	for _, n := range slices.Sorted(maps.Keys(vulturev1.TurnKind_name)) {
		kinds = append(kinds, stream.Turn(vulturev1.TurnKind(n)))
	}
	return kinds
}

// unspoken reports whether an event is no words of a person or an agent.
func unspoken(s store.Stored) bool {
	by := stream.Sent(stream.Said(s.Event), false)
	return by != stream.Person && by != stream.Agent ||
		body(s.Event, false) == ""
}

// exchanges joins what a person said to what was answered, and tells the
// turn each starts at.
func exchanges(turns []store.Stored) ([]topic.Exchange, []int) {
	var said []topic.Exchange
	var starts []int
	for i, s := range turns {
		by := stream.Sent(stream.Said(s.Event), false)
		if by == stream.Person || i == 0 {
			said = append(said, topic.Exchange{From: s.Time})
			starts = append(starts, i)
		}
		last := &said[len(said)-1]
		last.To = s.Time
		last.Text += body(s.Event, false) + "\n"
	}
	return said, starts
}

// extent is the line that says how long the talk is, why it stops, and how
// to ask for more.
func (p *pulling) extent(
	said []topic.Exchange, t topic.Talk, whole reached,
) string {
	line := fmt.Sprintf("a talk of %s, %s to %s. before it, %s; after it, "+
		"%s.", plural(t.To-t.From+1, "exchange", "exchanges"),
		p.q.date(said[t.From].From), p.q.date(said[t.To].To),
		because(t.Before, whole.start, "the session starts"),
		because(t.After, whole.end, "the session ends"))
	if t.Before == topic.Edge && t.After == topic.Edge {
		return line + "\n"
	}
	return line + fmt.Sprintf(` wider: {"pull":%s,"topic":%d}`+"\n",
		quoted(p.thing), p.q.req.Topic+1)
}

// because says why a talk stops at one end, where end is what is there when
// the whole of that side was read.
func because(why topic.End, whole bool, end string) string {
	switch {
	case why == topic.Words:
		return "the words change"
	case why == topic.Silence:
		return "a silence"
	case whole:
		return end
	}
	return "no more was looked at"
}
