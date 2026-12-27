// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package generate_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// wordsOf is the words of a text, in small letters.
func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// topicOf is the project and subject a question names.
func topicOf(t failer, question string) (project, subject string) {
	for _, w := range wordsOf(question) {
		if slices.Contains(generate.Projects, w) {
			project = w
		}
		if slices.Contains(generate.Subjects, w) {
			subject = w
		}
	}
	if project == "" || subject == "" {
		t.Fatalf("no topic in %q", question)
	}
	return project, subject
}

// about says whether a text names both halves of a topic.
func about(text, project, subject string) bool {
	words := wordsOf(text)
	return slices.Contains(words, project) &&
		slices.Contains(words, subject)
}

// shares is how much of one text's words are in another.
func shares(of, in string) float64 {
	words, other := wordsOf(of), wordsOf(in)
	found := 0
	for _, w := range words {
		if slices.Contains(other, w) {
			found++
		}
	}
	return float64(found) / float64(len(words))
}

// checkQuestions checks the answer key against the stream.
func checkQuestions(t failer, m *generate.Made, all []read) {
	events := index(all)
	planted := map[string]bool{}
	questions := m.Questions()
	for _, q := range questions {
		for _, key := range slices.Concat(q.Answers, q.Near) {
			planted[key] = true
		}
	}
	unsaid, forbidden := 0, 0
	for _, q := range questions {
		checkAnswers(t, q, all, events)
		checkNear(t, q, events)
		checkNothingElse(t, q, events, planted)
		if len(q.Answers) == 0 {
			unsaid++
		}
		if q.Forbidden != "" {
			forbidden++
		}
	}
	if unsaid == 0 || forbidden == 0 || len(questions) < 9 {
		t.Fatal(unsaid, forbidden, len(questions))
	}
}

// checkAnswers checks that answers exist, lie in the span, say what they
// should, and are about what was asked.
func checkAnswers(
	t failer, q generate.Question, all []read, events map[string]holding,
) {
	project, subject := topicOf(t, q.Words)
	for _, key := range q.Answers {
		h, ok := events[key]
		if !ok || !within(h.item, q.Span) ||
			!about(textOf(h.item.Event), project, subject) {
			t.Fatalf("%q is not answered by %q %+v", q.Words, key, h.item)
		}
		for _, say := range append(q.Says, q.Forbidden) {
			if !strings.Contains(textOf(h.item.Event), say) {
				t.Fatalf("%q does not say %q", textOf(h.item.Event), say)
			}
		}
		n := h.sessions[0]
		if !followed(all, n, q.Span) ||
			q.Agent != "" && all[n].name() != q.Agent {
			t.Fatalf("%q: %+v by %q", q.Words, q.Span, all[n].name())
		}
		if strings.Contains(q.Words, textOf(h.item.Event)) {
			t.Fatalf("%q repeats its answer", q.Words)
		}
	}
}

// checkNear checks that near misses exist, are not answers, and share most
// words with one.
func checkNear(
	t failer, q generate.Question, events map[string]holding,
) {
	for _, key := range q.Near {
		h, ok := events[key]
		if !ok || slices.Contains(q.Answers, key) {
			t.Fatalf("%q: near miss %q", q.Words, key)
		}
		close := func(answer string) bool {
			text := textOf(events[answer].item.Event)
			return shares(textOf(h.item.Event), text) > 0.5 ||
				shares(text, textOf(h.item.Event)) > 0.5
		}
		if !slices.ContainsFunc(q.Answers, close) {
			t.Fatalf("%q: %q is not near", q.Words, textOf(h.item.Event))
		}
	}
}

// checkNothingElse checks that only planted events speak of the topic, and
// none at all when the question has no answer.
func checkNothingElse(
	t failer, q generate.Question, events map[string]holding,
	planted map[string]bool,
) {
	project, subject := topicOf(t, q.Words)
	for key, h := range events {
		if !about(textOf(h.item.Event), project, subject) {
			continue
		}
		if !planted[key] || len(q.Answers) == 0 {
			t.Fatalf("%q: also spoken of in %q", q.Words, textOf(h.item.Event))
		}
	}
}

// TestMore checks that a bigger plan has more facts, spread over the time,
// with the same ones asked of each time.
//
//	tests: New, Made.Questions
//	behaviour: a bigger plan has many more facts, spread over several months
//	ft:id=karl.generate.more
//	ft:role=correctness
//	ft:inputs=seeded-rng:0
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestMore(t *testing.T) {
	t.Parallel()
	small := generate.New(generate.Plan{})
	big := generate.New(generate.Plan{Sessions: 120, Events: 12000})
	if len(big.Questions()) < 5*len(small.Questions()) {
		t.Fatal(len(small.Questions()), len(big.Questions()))
	}
	events := index(readAll(t, big))
	months := map[string]bool{}
	for _, q := range big.Questions() {
		for _, key := range q.Answers {
			months[events[key].item.Time.Format("2006-01")] = true
		}
	}
	if len(months) < 4 {
		t.Fatal(months)
	}
}

// TestFewer checks that a small plan has one fact of each sort.
//
//	tests: New, Made.Questions
//	behaviour: a small plan asks each sort of question once
//	anti-test of: TestMore
//	ft:id=karl.generate.fewer
//	ft:role=correctness
//	ft:inputs=seeded-rng:0
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestFewer(t *testing.T) {
	t.Parallel()
	kinds := map[string]int{}
	for _, q := range generate.New(generate.Plan{}).Questions() {
		kinds[q.Kind]++
	}
	if len(kinds) != 11 || slices.Max(slices.Collect(maps.Values(kinds))) != 1 {
		t.Fatal(kinds)
	}
}

// TestQuestionsCopied checks that a caller cannot change the answer key.
//
//	tests: Made.Questions
//	behaviour: changing what Questions gave leaves the answer key as it was
//	ft:id=karl.generate.questions_copied
//	ft:role=correctness
//	ft:inputs=seeded-rng:0
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestQuestionsCopied(t *testing.T) {
	t.Parallel()
	m := generate.New(generate.Plan{})
	got := m.Questions()
	got[0].Answers[0] = "changed"
	if m.Questions()[0].Answers[0] == "changed" {
		t.Fatal("the key was changed")
	}
}

// TestAlso checks that a caller's sources come last, as they are.
//
//	tests: Plan.Also, Made.Sources
//	behaviour: a caller's sources follow the made ones unchanged
//	ft:id=karl.generate.also
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestProperties
//	added: 2026-12-22
func TestAlso(t *testing.T) {
	t.Parallel()
	own := stream.Source{
		Session: stream.Session{Key: "own"}, Stamp: "s",
		Items: func(yield func(stream.Item, error) bool) {
			yield(stream.Item{Key: "mine", Event: &vulturev1.Event{}}, nil)
		},
	}
	m := generate.New(generate.Plan{Also: []stream.Source{own}})
	all := readAll(t, m)
	last := all[len(all)-1]
	if len(all) != m.Plan().Sessions+1 || last.session.Key != "own" ||
		last.all[0].Key != "mine" {
		t.Fatalf("got %+v", last)
	}
}

// TestStops checks that a reader can stop at any point.
//
//	tests: Made.Sources
//	behaviour: a reader may stop after any item without a panic
//	ft:id=karl.generate.stops
//	ft:role=correctness
//	ft:inputs=seeded-rng:0
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestProperties
//	added: 2026-12-22
func TestStops(t *testing.T) {
	t.Parallel()
	own := stream.Source{Items: func(func(stream.Item, error) bool) {}}
	m := generate.New(generate.Plan{Also: []stream.Source{own, own}})
	for stop := range 6 {
		for source := range m.Sources() {
			n := 0
			for range source.Items {
				if n++; n > stop {
					break
				}
			}
		}
	}
	for _, stop := range []int{1, m.Plan().Sessions + 1} {
		seen := 0
		for range m.Sources() {
			if seen++; seen == stop {
				break
			}
		}
	}
}

// TestWindow checks the ends a plan is filled out with.
//
//	tests: Made.Plan
//	behaviour: missing, close or fine ends are filled out as Plan says
//	ft:id=karl.generate.window
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestWindow(t *testing.T) {
	t.Parallel()
	at := time.Date(2040, 5, 6, 7, 8, 9, 0, time.UTC)
	const half, day = 180 * 24 * time.Hour, 24 * time.Hour
	var no time.Time
	for _, c := range []struct{ from, to, first, last time.Time }{
		{at, no, at, at.Add(half)},
		{no, at, at.Add(-half), at},
		{at, at.Add(half / 2), at, at.Add(half / 2)},
		{at, at.Add(time.Hour), at, at.Add(day)},
		{at.Add(1), at.Add(half + 1), at.Add(time.Millisecond),
			at.Add(half)},
	} {
		got := generate.New(generate.Plan{From: c.from, To: c.to}).Plan()
		if !got.From.Equal(c.first) || !got.To.Equal(c.last) {
			t.Errorf("%v to %v became %v to %v",
				c.from, c.to, got.From, got.To)
		}
	}
}
