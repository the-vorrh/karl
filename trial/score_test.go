// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/recall"
)

// The things asked of every question's answer.
const (
	// inThree is that an answer is among the first three.
	inThree = "answer in first three"
	// onTop is that no near miss comes above the best answer.
	onTop = "no near miss above"
	// allGiven is that every copy of a repeated paste can be had.
	allGiven = "every copy given"
	// owned is that every line given to a question with no answer says it
	// lacks some of the topic.
	owned = "each line says what it lacks"
	// claimed is that the answering line says it lacks none of the topic.
	claimed = "answer lacks none of the topic"
	// partial is that such a question gets no line on its whole topic.
	partial = "no line on the topic"
)

// miss is where recall is known to fall short.
type miss struct {
	// n is how many of the kind's questions miss.
	n int
	// why is the reason.
	why string
}

// known are the misses there are. A count that changes either way fails,
// so that a miss which is mended is taken off this list.
var known = map[string]miss{
	"change-now: " + onTop: {4, "the decision that was replaced, and a " +
		"doubt about it, are shorter than the one that replaced it, so " +
		"they lead; all three are given with their dates"},
	"decision-dated: " + inThree: {1, "filing stems to file, rarer " +
		"here than the project, so lines about a file have more of " +
		"the question than the decision does"},
	"decision: " + onTop: {2, "a line saying no decision was made has " +
		"as many of the words; it ties and is newer, or scores a little " +
		"better, so it leads"},
}

// rank is the place of the best of some events among what was found, or a
// place past the last.
func rank(found []string, keys []string) int {
	best := len(found)
	for _, key := range keys {
		if at := slices.Index(found, refOf(key)); at >= 0 {
			best = min(best, at)
		}
	}
	return best
}

// matchedAll says whether any line given holds every word of the topic.
func matchedAll(a recall.Answer, topic []string) bool {
	return slices.ContainsFunc(a.Found, func(f recall.Found) bool {
		for _, word := range topic {
			if !slices.Contains(f.Matched, word) {
				return false
			}
		}
		return true
	})
}

// whole tells a line that does not say it lacks any of the topic.
func whole(topic []string) func(recall.Found) bool {
	return func(f recall.Found) bool {
		return !slices.ContainsFunc(f.Lacks, func(word string) bool {
			return slices.Contains(topic, word)
		})
	}
}

// copies are the refs of the other places that lines were said.
func copies(a recall.Answer) []string {
	var also []string
	for _, f := range a.Found {
		for _, s := range f.Also {
			also = append(also, s.Ref)
		}
	}
	return also
}

// checks says which of the things asked of a question hold.
func checks(q generate.Question, a recall.Answer) map[string]bool {
	if len(q.Answers) == 0 {
		return map[string]bool{
			owned:   !slices.ContainsFunc(a.Found, whole(q.Topic)),
			partial: !matchedAll(a, q.Topic),
		}
	}
	found := refs(a)
	best := rank(found, q.Answers)
	got := map[string]bool{
		inThree: best < min(3, len(found)),
		claimed: best < len(found) && whole(q.Topic)(a.Found[best]),
	}
	if len(q.Near) > 0 {
		got[onTop] = best < len(found) && best < rank(found, q.Near)
	}
	if q.Kind == "paste" {
		found = append(found, copies(a)...)
		got[allGiven] = !slices.ContainsFunc(q.Answers, func(k string) bool {
			return !slices.Contains(found, refOf(k))
		})
	}
	return got
}

// scores counts, for each kind of question and check, how many were asked
// and how many missed.
func scores(
	t testing.TB, w *world, answers []recall.Answer,
) (asked, missed map[string]int) {
	t.Helper()
	asked, missed = map[string]int{}, map[string]int{}
	for i, q := range w.made.Questions() {
		a := answers[i]
		for check, held := range checks(q, a) {
			name := q.Kind + ": " + check
			asked[name]++
			if !held {
				missed[name]++
				t.Logf("miss: %s: %q gave %d", name, terms(q), a.Total)
			}
		}
	}
	return asked, missed
}

// TestScore asks every question of the answer key and holds recall to
// what it is known to get right.
//
//	tests: collect.Run, Recall.Follow, Recall.Find
//	behaviour: every question is answered but for the misses listed
//	ft:id=karl.trial.score
//	ft:role=regression
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic;logs-telemetry-in-loop
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestScore(t *testing.T) {
	t.Parallel()
	asked, missed := scores(t, shared(t), sharedAnswers(t))
	for _, name := range slices.Sorted(maps.Keys(asked)) {
		t.Logf("%-40s %d of %d", name, asked[name]-missed[name],
			asked[name])
		if want := known[name]; missed[name] != want.n {
			t.Errorf("%s: %d missed, %d known to (%s)",
				name, missed[name], want.n, want.why)
		}
	}
	for name := range known {
		if asked[name] == 0 {
			t.Errorf("%s is listed and never asked", name)
		}
	}
}

// heldOut is a history that nothing was tuned to: another seed, more names,
// more sessions and fewer events in each.
var heldOut = generate.Plan{
	Seed: 7919, Names: 7, Sessions: 90, Events: 3600,
}

// BenchmarkHeldOut scores the held out history as TestScore does, and
// holds it to nothing.
//
//	tests: Recall.Find
//	behaviour: reports the score on a history ranking was not tuned to
//	ft:id=karl.trial.held_out
//	ft:role=hot-path
//	ft:inputs=seeded-rng:7919
//	ft:constraints=deterministic;logs-telemetry-in-loop
//	ft:objective=none
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkHeldOut(b *testing.B) {
	for b.Loop() {
		w := filled(b, heldOut)
		said := asked(b, w, w.recall)
		asked, missed := scores(b, w, said)
		all, held := 0, 0
		for _, name := range slices.Sorted(maps.Keys(asked)) {
			b.Logf("%-40s %d of %d", name, asked[name]-missed[name],
				asked[name])
			all, held = all+asked[name], held+asked[name]-missed[name]
		}
		b.ReportMetric(float64(held), "held")
		b.ReportMetric(float64(all), "checks")
	}
}
