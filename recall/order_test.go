// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/stream"
)

// lines are what was found, in the order found.
func lines(a Answer) (got []string) {
	for _, f := range a.Found {
		got = append(got, said(f))
	}
	return got
}

// ordered checks the order a query gives over turns said an hour apart,
// oldest first.
func ordered(t *testing.T, turns []string, query string, want ...string) Answer {
	t.Helper()
	p := emptied(t)
	p.put(turns...)
	a := find(t, fresh(t, p), query, 9)
	if !slices.Equal(lines(a), want) {
		t.Errorf("%q: got %q, want %q", query, lines(a), want)
	}
	return a
}

// wordy is a turn that answers more of a question than the terse one, in
// so many words that it scores less.
const wordy = "narwhal seen near a walrus far out past the breakwater " +
	"beyond every buoy we had laid that season or the season before it"

// TestCoverageFirst checks that answering more of the question beats
// scoring higher on less of it.
//
//	tests: Recall.Find, better
//	behaviour: a line with more of the query comes before a better scorer
//	ft:id=karl.recall.order.coverage_first
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestCoverageFirst(t *testing.T) {
	t.Parallel()
	terse := "walrus walrus walrus walrus"
	// Narwhals are common here, so missing one costs a line little score.
	p := emptied(t)
	p.put(wordy, terse, "narwhal one", "narwhal two", "narwhal three",
		"narwhal four", "narwhal five")
	a := find(t, fresh(t, p), "walrus narwhal", 9)
	if got := lines(a); got[0] != wordy || got[1] != terse {
		t.Fatalf("got %q", got)
	}
	if a.Found[0].Score >= a.Found[1].Score {
		t.Errorf("the fixture proves nothing: %v over %v",
			a.Found[0].Score, a.Found[1].Score)
	}
}

// TestNewerFirst checks that of two lines that tie the newer leads.
//
//	tests: Recall.Find, better
//	behaviour: of lines that cover and score alike, the newer is first
//	ft:id=karl.recall.order.newer_first
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestNewerFirst(t *testing.T) {
	t.Parallel()
	old := "the heron sorts by height"
	now := "the heron sorts by maker"
	a := ordered(t, []string{old, now}, "heron sorts", now, old)
	if x, y := a.Found[0].Score, a.Found[1].Score; x != y {
		t.Errorf("the fixture proves nothing: %v and %v", x, y)
	}
}

// TestBetterStays checks that a line only a little better stays ahead
// of a newer one.
//
//	tests: Recall.Find, better
//	behaviour: a score a little ahead is not overtaken by a newer line
//	anti-test of: TestNewerFirst
//	ft:id=karl.recall.order.better_stays
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestBetterStays(t *testing.T) {
	t.Parallel()
	best := "an ibis on the flats"
	later := "an ibis was on the flats"
	a := ordered(t, []string{best, later}, "ibis", best, later)
	if ratio := a.Found[1].Score / a.Found[0].Score; ratio < 0.8 {
		t.Errorf("the fixture proves nothing: ratio %v", ratio)
	}
}

// TestUndatedLast checks that of lines about as good, one with no time
// comes after those that have one.
//
//	tests: better
//	behaviour: an undated line comes after dated ones that are as good
//	ft:id=karl.recall.order.undated_last
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestNewerFirst
//	added: 2026-12-22
func TestUndatedLast(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.hold(time.Time{}, turn("egret undated"), "one")
	p.hold(at(1), turn("egret early"), "two")
	p.hold(at(9000), turn("egret later"), "one")
	got := lines(find(t, fresh(t, p), "egret", 9))
	want := []string{"egret later", "egret early", "egret undated"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// TestMissing checks what an answer says is missing, line by line and over
// the whole span.
//
//	tests: Answer.judge, Answer.explain
//	behaviour: says what each line lacks, what none has, and if one had all
//	ft:id=karl.recall.order.missing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestMissing(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("the kestrel nests in the quarry", "a kestrel was hunting")
	r := fresh(t, p)
	for query, want := range map[string]string{
		"kestrel quarry":       "true [] [] [quarry]",
		"kestrel nesting":      "true [] [] [nesting]",
		"kestrel eggs":         "false [eggs] [eggs] [eggs]",
		"eggs":                 "false [eggs]",
		"quarry hunting":       "false [] [quarry] [hunting]",
		"kestrel owl the eggs": "false [owl eggs] [owl eggs] [owl eggs]",
	} {
		a := find(t, r, query, 9)
		got := fmt.Sprint(a.Complete, " ", a.Absent)
		for _, f := range a.Found {
			got += " " + fmt.Sprint(f.Lacks)
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", query, got, want)
		}
	}
}

// pasted is one notice pasted several times, hours apart but for the last
// two, and one that differs.
func pasted(t *testing.T) *past {
	p := emptied(t)
	for _, minute := range []int{0, 100, 200, 300, 400, 500, 501} {
		p.hold(at(minute), turn("notice 7 lapwing"), "one")
	}
	// Something else said within the last copy's moment is no copy.
	p.hold(at(499), turn("a lapwing by the far hedge this cold morning"),
		"one")
	p.hold(at(900), turn("notice 8 lapwing"), "two")
	return p
}

// TestAlso checks that a repeated thing is given once, with when and where
// the other copies were, and how many more there are.
//
//	tests: Found.echoes, note.said
//	behaviour: lists the other copies of a line, newest first, and the rest
//	ft:id=karl.recall.order.also
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAnswer
//	added: 2026-12-22
func TestAlso(t *testing.T) {
	t.Parallel()
	a := find(t, fresh(t, pasted(t)), "lapwing", 9)
	if len(a.Found) != 2 || a.Found[0].Also != nil {
		t.Fatalf("got %+v", a.Found)
	}
	f := a.Found[1]
	var got []int64
	for _, s := range f.Also {
		if s.Time.IsZero() || len(s.Ref) != 32 || s.Ref == f.Ref {
			t.Errorf("said %+v", s)
		}
		got = append(got, s.ID)
	}
	// The newest of the seven is the line, in the same moment as the next.
	if f.ID != 7 || !slices.Equal(got, []int64{6, 5, 4, 3}) || f.More != 2 {
		t.Errorf("line %d, also %v and %d more", f.ID, got, f.More)
	}
}

// shape is what of an answer must not depend on the order of reading.
func shape(a Answer) string {
	var out strings.Builder
	for _, f := range a.Found {
		fmt.Fprint(&out, f.Ref, " ", f.Session, " ", f.Matches)
		for _, s := range f.Also {
			fmt.Fprint(&out, " ", s.Ref)
		}
		out.WriteString("\n")
	}
	return out.String()
}

// sessionsOf are four sessions: one, a fork of it that sorts before it
// and shares a line, and two with lines alike in every way but ref.
func sessionsOf() map[string][]stream.Item {
	shared := line("s1", 10, turn("godwit shared by both"))
	return map[string][]stream.Item{
		"b-origin": {shared, line("o1", 50, turn("godwit after"))},
		"a-fork":   {shared, line("f1", 55, turn("godwit own"))},
		"c-other":  {line("x1", 70, turn("godwit twin"))},
		"d-other":  {line("x2", 70, turn("godwit kin"))},
	}
}

// readIn builds a store by reading the sessions in an order, and answers.
func readIn(t *testing.T, order []string) string {
	p := emptied(t)
	held := sessionsOf()
	for _, key := range order {
		about := session(key, "")
		if key == "a-fork" {
			about.About.SetForkedFrom("id-b-origin")
		}
		_, err := p.store.Put(context.Background(), about, held[key])
		if err != nil {
			t.Fatal(err)
		}
	}
	r := opened(t, p.store, filepath.Join(t.TempDir(), "index"))
	follow(t, r)
	return shape(find(t, r, "godwit", 9))
}

// TestReadOrder checks that the answer is the same whichever source was
// read first, and that what a fork shares is counted where it began.
//
//	tests: better, home
//	behaviour: the order of reading sources changes nothing in an answer
//	ft:id=karl.recall.order.read_order
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestNewerFirst
//	added: 2026-12-22
func TestReadOrder(t *testing.T) {
	t.Parallel()
	first := readIn(t, []string{"b-origin", "a-fork", "c-other", "d-other"})
	other := readIn(t, []string{"d-other", "c-other", "a-fork", "b-origin"})
	if first != other || !strings.Contains(first, " b-origin ") {
		t.Errorf("one order gave\n%sand the other\n%s", first, other)
	}
}
