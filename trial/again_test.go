// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/stream"
)

// unstamped are the sources with no stamps, so that each is read again.
func unstamped(all []stream.Source) []stream.Source {
	got := slices.Clone(all)
	for i := range got {
		got[i].Stamp = ""
	}
	return got
}

// TestAgainAddsNothing gives a store the same sources twice more.
//
//	tests: collect.Run
//	behaviour: sources already collected add nothing, read again or not
//	ft:id=karl.trial.again
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAgainAddsNothing(t *testing.T) {
	t.Parallel()
	w := filled(t, small)
	marked := w.gather(t, w.sources)
	read := w.gather(t, unstamped(w.sources))
	n := len(w.sources)
	if marked.Unchanged != n || marked.Added != 0 {
		t.Fatalf("with stamps: %+v", marked)
	}
	if read.Stored != n || read.Added != 0 {
		t.Fatalf("without: %+v", read)
	}
}

// TestNewSourcesAdd gives a store another stream after the first.
//
//	tests: collect.Run
//	behaviour: events not yet collected are added
//	anti-test of: TestAgainAddsNothing
//	ft:id=karl.trial.new_adds
//	ft:role=correctness
//	ft:inputs=seeded-rng:1,2
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestNewSourcesAdd(t *testing.T) {
	t.Parallel()
	w := filled(t, small)
	other := small
	other.Seed++
	got := w.gather(t, sourcesOf(t, generate.New(other)))
	if got.Added < small.Events {
		t.Fatalf("%+v", got)
	}
}

// answers are the refs of each thing said, best first.
func answers(said []recall.Answer) [][]string {
	var got [][]string
	for _, a := range said {
		got = append(got, refs(a))
	}
	return got
}

// differing counts the questions two sets of answers differ on.
func differing(a, b [][]string) (n int) {
	for i := range a {
		if !slices.Equal(a[i], b[i]) {
			n++
		}
	}
	return n
}

// reordered is how many questions may have other lines among the
// first three when the sources come last first.
const reordered = 0

// weights are the scores of each question's lines, and how many matched.
func weights(said []recall.Answer) []string {
	var got []string
	for _, a := range said {
		scores := []float64{}
		for _, f := range a.Found {
			scores = append(scores, f.Score)
		}
		got = append(got, fmt.Sprint(a.Total, a.Moments, scores))
	}
	return got
}

// firstThree cuts each question's lines to the first three.
func firstThree(all [][]string) [][]string {
	for i := range all {
		all[i] = all[i][:min(3, len(all[i]))]
	}
	return all
}

// turned is a world whose sources were collected last first.
func turned(t *testing.T) *world {
	t.Helper()
	w := opened(t, plan)
	back := slices.Clone(w.sources)
	slices.Reverse(back)
	w.gather(t, back)
	w.follow(t)
	return w
}

// TestOtherOrder collects the sources last first, into a store of its own.
//
//	tests: collect.Run, Recall.Find
//	behaviour: in another order every score and line is the same
//	ft:id=karl.trial.other_order
//	ft:role=regression
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestOtherOrder(t *testing.T) {
	t.Parallel()
	first, w := sharedAnswers(t), turned(t)
	last := asked(t, w, w.recall)
	if !slices.Equal(weights(first), weights(last)) {
		t.Fatal("the order changed a score or a count")
	}
	a, b := firstThree(answers(first)), firstThree(answers(last))
	if n := differing(a, b); n != reordered {
		t.Fatalf("%d questions answered otherwise, %d known to be",
			n, reordered)
	}
}

// TestReopened opens the saved index again and asks it without following.
//
//	tests: recall.Open, Recall.Find
//	behaviour: an index read back from disk answers as it did
//	ft:id=karl.trial.reopened
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestReopened(t *testing.T) {
	t.Parallel()
	w := shared(t)
	again := indexAt(t, w.store, w.index)
	want := answers(sharedAnswers(t))
	if n := differing(want, answers(asked(t, w, again))); n != 0 {
		t.Fatalf("%d questions answered otherwise", n)
	}
}

// TestNotSaved asks an index that has nothing on disk and has not followed.
// What it says scores as no answer to anything, which shows that the score
// can tell an answer from none.
//
//	tests: recall.Open, Recall.Find
//	behaviour: an index with no file answers nothing, and scores nothing
//	anti-test of: TestReopened
//	ft:id=karl.trial.not_saved
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestNotSaved(t *testing.T) {
	t.Parallel()
	w := shared(t)
	empty := indexAt(t, w.store, filepath.Join(t.TempDir(), "none"))
	said := asked(t, w, empty)
	for _, got := range answers(said) {
		if len(got) != 0 {
			t.Fatal(got)
		}
	}
	put, missed := scores(t, w, said)
	for _, q := range w.made.Questions() {
		name := q.Kind + ": " + inThree
		if len(q.Answers) > 0 && missed[name] != put[name] {
			t.Fatalf("%s: %d of %d missed", name, missed[name], put[name])
		}
	}
}
