// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package topic

import (
	"testing"
	"time"
)

// talk is exchanges, each so many minutes after the one before.
func talk(said ...any) []Exchange {
	at := time.Date(2001, 2, 3, 4, 5, 0, 0, time.UTC)
	var all []Exchange
	for i := 0; i < len(said); i += 2 {
		at = at.Add(time.Duration(said[i].(int)) * time.Minute)
		all = append(all, Exchange{From: at, To: at, Text: said[i+1].(string)})
	}
	return all
}

// made is a talk of boats, with an aside in it, between two others.
func made(silence int) []Exchange {
	return talk(0, "bake the bread with rye flour", 1, "knead rye bread again",
		1, "the harbour ferry leaves", 1, "a ferry crosses the harbour",
		1, "is it raining", 1, "harbour lights and the ferry",
		silence, "the ferry in the harbour sank", 1, "count some prime numbers",
		1, "prime numbers never end")
}

// TestATalkIsFoundInALonger starts in the middle of a talk that has another
// on each side and an aside within.
//
//	tests: Around, grower.grow, grower.kept, vectors, vector.cosine
//	behaviour: keeps the talk and its aside, and stops where the words change
//	ft:id=karl.topic.found
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestATalkIsFoundInALonger(t *testing.T) {
	t.Parallel()
	all := made(1)
	for at := 2; at <= 6; at++ {
		if at == 4 {
			continue
		}
		if got := Around(all, at, 1); got != (Talk{2, 6, Words, Words}) {
			t.Errorf("from %d: %+v", at, got)
		}
	}
}

// TestASilenceAsksForMore says the same words after a week.
//
//	tests: patient, grower.silence
//	behaviour: a long silence ends a talk its words would have gone on with
//	anti-test of: TestATalkIsFoundInALonger
//	ft:id=karl.topic.silence
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestASilenceAsksForMore(t *testing.T) {
	t.Parallel()
	got := Around(made(7*24*60), 3, 1)
	if got != (Talk{2, 5, Words, Silence}) {
		t.Errorf("%+v", got)
	}
	if half, one := patient(0), patient(usual); half != 0.5 || one != 1 {
		t.Errorf("after none %v, after the usual %v", half, one)
	}
}

// TestWiderTakesInNoLess asks for more and more of one talk.
//
//	tests: Around
//	behaviour: wider gives more until there is no more, and holds the start
//	ft:id=karl.topic.wider
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-24
func TestWiderTakesInNoLess(t *testing.T) {
	t.Parallel()
	for _, silence := range []int{1, 60, 7 * 24 * 60} {
		all := made(silence)
		for at := range all {
			was := Around(all, at, 1)
			for wider := 2; wider < 30; wider++ {
				got := Around(all, at, wider)
				if got.From > max(was.From-1, 0) ||
					got.To < min(was.To+1, len(all)-1) ||
					got.From > at || got.To < at {
					t.Fatalf("%d wider %d: %+v after %+v", at, wider, got, was)
				}
				was = got
			}
		}
	}
}

// TestNothingInCommon starts at an exchange of no words, and at one alone.
//
//	tests: Around, vector.cosine
//	behaviour: words of nothing are like nothing, and one alone is a talk
//	anti-test of: TestATalkIsFoundInALonger
//	ft:id=karl.topic.nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestNothingInCommon(t *testing.T) {
	t.Parallel()
	all := talk(0, "ferry", 1, "", 1, "ferry", 1, "ferry")
	if got := Around(all, 1, 1); got != (Talk{1, 1, Edge, Words}) {
		t.Errorf("%+v", got)
	}
	if got := Around(all[:1], 0, 1); got != (Talk{0, 0, Edge, Edge}) {
		t.Errorf("alone: %+v", got)
	}
}
