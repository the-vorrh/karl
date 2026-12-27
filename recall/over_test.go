// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"fmt"
	"testing"
	"time"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// morning is a session with a person's turn every other minute for so many,
// an agent's after each, and a command before them all.
func morning(t *testing.T, turns int) *karl {
	k := real(t)
	items := []stream.Item{line("cmd", 1, turn("<command-name>/compact"+
		"</command-name> and a long tail of made up words"))}
	for i := range turns {
		reply := of(vulturev1.TurnKind_TURN_KIND_PLAIN, "answered")
		reply.GetTurn().SetRole(vulturev1.Role_ROLE_ASSISTANT)
		items = append(items,
			line(fmt.Sprint("p", i), 2+2*i, turn(fmt.Sprintf(
				"turn %02d of a talk about a made up otter", i))),
			line(fmt.Sprint("a", i), 3+2*i, reply))
	}
	k.put(t, session("a", ""), items...)
	return k
}

// TestABusyMorningIsToldThrough asks for a morning of 44 turns with no long
// quiet, which a find gives as one line.
//
//	tests: Recall.Over, stretches, stretch.halve, Recall.opener
//	behaviour: tells a talk from its start to its end in many lines, in order
//	ft:id=karl.recall.over.morning
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestQuietAndCrowdedTimes
//	added: 2026-12-24
func TestABusyMorningIsToldThrough(t *testing.T) {
	t.Parallel()
	k := morning(t, 43)
	span := stream.Span{From: at(0), To: at(200)}
	found, err := k.recall.Find(t.Context(), "", span, 5)
	if err != nil || len(found.Found) != 1 {
		t.Fatalf("a find gave %d lines, %v", len(found.Found), err)
	}
	got, err := k.recall.Over(t.Context(), span, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Found) != 12 || got.Total != 44 || got.Moments != 12 {
		t.Fatalf("%d lines of %d turns", len(got.Found), got.Total)
	}
	if first := got.Found[0]; first.Snippet[:7] != "turn 00" ||
		!first.First.Equal(at(1)) {
		t.Errorf("it begins with %q at %v", first.Snippet, first.First)
	}
	turns, last := 0, time.Time{}
	for _, f := range got.Found {
		if !f.First.After(last) || f.Last.Before(f.First) {
			t.Errorf("%v to %v, after %v", f.First, f.Last, last)
		}
		turns, last = turns+f.Matches, f.Last
	}
	if turns != 44 || !last.Equal(at(86)) {
		t.Errorf("%d turns told, to %v", turns, last)
	}
}

// TestQuietAndCrowdedTimes asks for a time with nothing in it, one where
// only an agent spoke, and more talks than there are lines for.
//
//	tests: Recall.Over, fullest
//	behaviour: says nothing of nothing, takes an agent's words when there are no others, and leaves out the shortest talks
//	anti-test of: TestABusyMorningIsToldThrough
//	ft:id=karl.recall.over.edges
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-24
func TestQuietAndCrowdedTimes(t *testing.T) {
	t.Parallel()
	k := morning(t, 2)
	reply := of(vulturev1.TurnKind_TURN_KIND_PLAIN, "worked alone")
	reply.GetTurn().SetRole(vulturev1.Role_ROLE_ASSISTANT)
	k.put(t, session("b", ""), line("alone", 500, reply))
	for i := range 3 {
		talk := session(fmt.Sprint("c", i), "")
		var said []stream.Item
		for j := range 3 - i {
			said = append(said, line(fmt.Sprint("c", i, j), 1000+100*i+j,
				turn(fmt.Sprint("talk ", i, " turn ", j))))
		}
		k.put(t, talk, said...)
	}
	for _, c := range []struct {
		from, to, most      int
		lines, total, talks int
		first               string
	}{
		{300, 400, 5, 0, 0, 0, ""},
		{400, 600, 5, 1, 1, 1, "worked alone"},
		{1000, 1300, 2, 2, 6, 3, "talk 0 turn 0"},
	} {
		got, err := k.recall.Over(t.Context(),
			stream.Span{From: at(c.from), To: at(c.to)}, c.most)
		if err != nil || len(got.Found) != c.lines ||
			got.Total != c.total || got.Moments != c.talks {
			t.Fatalf("%+v: %+v %v", c, got, err)
		}
		if c.lines > 0 && got.Found[0].Snippet != c.first {
			t.Errorf("it begins with %q", got.Found[0].Snippet)
		}
	}
}
