// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/stream"
)

// inputs are what each line found was given, or said, sorted.
func inputs(a Answer) []string {
	var all []string
	for _, f := range a.Found {
		all = append(all, said(f))
	}
	slices.Sort(all)
	return all
}

// transcript is where the made sessions of these tests are kept.
const transcript = "~/.claude/projects/p/s.jsonl"

// TestKarlDoesNotAnswerWithItsAsking runs a command once, asks about it,
// greps transcripts for it and asks karl of it: a search gives the run and
// the question, and says what it left out.
//
//	tests: Recall.Find, Recall.Naming, Recall.latest
//	behaviour: lookups are left out, counted, and given when asked for
//	ft:id=karl.recall.lookup.asking
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestKarlDoesNotAnswerWithItsAsking(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	run, ask := running("harden karl"), "did you run harden on karl"
	grep := running("grep -c harden " + transcript)
	asked := `{"find":"harden"}`
	p.add(call("Bash", run))
	p.add(turn(ask))
	p.add(call("Bash", grep))
	p.add(call("mcp__karl__karl", asked))
	// A read of a session, from where its session then was.
	p.add(moved("/h/.codex/sessions"))
	p.add(call("Read", `{"file_path":"harden.jsonl"}`))
	at := indexPath(t)
	follow(t, opened(t, p.store, at))
	// As it is read back from what was saved.
	r := opened(t, p.store, at)
	ctx := context.Background()
	// One more that nothing has followed yet.
	p.add(call("Grep", `{"pattern":"harden","path":"`+transcript+`"}`))
	for _, c := range []struct {
		query   string
		lookups bool
		lines   int
		left    int
	}{
		{"harden", false, 2, 3}, {"harden", true, 5, 0},
		{"", false, 2, 4}, {"", true, 6, 0},
	} {
		span := stream.Span{Lookups: c.lookups}
		a, err := r.Find(ctx, c.query, span, 9)
		if err != nil || len(a.Found) != c.lines || a.Lookups != c.left {
			t.Errorf("%q %v: %d lines, %d left out, %v: %q", c.query,
				c.lookups, len(a.Found), a.Lookups, err, inputs(a))
		}
		if c.query == "" && !c.lookups && a.Total != 2 {
			t.Error("the latest counted", a.Total)
		}
	}
	for lookups, want := range map[bool][2]int{false: {0, 1}, true: {1, 0}} {
		n, err := r.Naming(ctx, Asked{Path: "s.jsonl", Mentions: true},
			stream.Span{Lookups: lookups}, 9)
		if err != nil || n.Total != want[0] || n.Lookups != want[1] {
			t.Error("of the path:", n.Total, n.Lookups, err)
		}
	}
}

// TestWhatActsIsNotLeftOut has a lookup joined to an act, a grep of code and
// a file that is only named like karl.
//
//	tests: Recall.Find
//	behaviour: what does more than look into history is found as ever
//	anti-test of: TestKarlDoesNotAnswerWithItsAsking
//	ft:id=karl.recall.lookup.acts
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestWhatActsIsNotLeftOut(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	for _, line := range []string{
		"grep harden " + transcript + " && game push",
		"grep -rn harden /src/karl",
		"cat ~/notes/karl.md | grep harden",
	} {
		p.add(call("Bash", running(line)))
	}
	r := fresh(t, p)
	for _, query := range []string{"harden", ""} {
		a, err := r.Find(context.Background(), query, stream.Span{}, 9)
		if err != nil || len(a.Found) != 3 || a.Lookups != 0 {
			t.Errorf("%q: %d left out, %v: %q", query, a.Lookups, err,
				inputs(a))
		}
	}
}

// TestWhatTellsGoesAboveWhatAsks says a thing and then asks it in the same
// words.
//
//	tests: walk.compare, onlyAsks
//	behaviour: of two that match alike, what tells goes above what asks,
//	though the question is newer
//	ft:id=karl.recall.asks.order
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestWhatTellsGoesAboveWhatAsks(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("harden ran.", "harden ran?")
	a := find(t, fresh(t, p), "harden ran", 9)
	if len(a.Found) != 2 || said(a.Found[0]) != "harden ran." {
		t.Errorf("%q", inputs(a))
	}
}

// TestWhatOnlyAsks reads questions with a mark and without, and words that
// tell something too.
//
//	tests: onlyAsks
//	behaviour: words only ask when each sentence of them is a question
//	ft:id=karl.recall.asks.only
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestWhatOnlyAsks(t *testing.T) {
	t.Parallel()
	for words, want := range map[string]bool{
		"did you run game harden against karl": true,
		"so are you using karl itself?":        true,
		"what ran? where? v1.2.3 of it?":       true,
		"is main.go done":                      true,
		"I ran it. did you see?":               false,
		"harden ran":                           false,
		"did you run it? i did.":               false,
		"why. because.":                        false,
		"":                                     false,
		"?!":                                   false,
	} {
		if got := onlyAsks(words); got != want {
			t.Errorf("%q: %v", words, got)
		}
	}
}
