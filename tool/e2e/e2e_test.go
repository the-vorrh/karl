// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

// Package e2e_test asks the tool every question of a made history, through
// a real store and recall, and looks for the answer in the text.
package e2e_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/tool"
)

// TestMain runs the test beside a Postgres of its own.
//
//	tests: pgtest.Start
//	behaviour: the package's test runs beside a throwaway Postgres
//	ft:id=karl.tool.e2e.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestMain(m *testing.M) {
	stop := pgtest.Start()
	code := m.Run()
	stop()
	os.Exit(code)
}

// plan is the history the trial scores.
var plan = generate.Plan{Seed: 1, Sessions: 48, Events: 4800}

// world is a made history, collected and followed.
type world struct {
	made  *generate.Made
	store *store.Store
	karl  tool.Karl
}

// filled collects a made history into an empty store and follows it.
func filled(t *testing.T) world {
	t.Helper()
	return filledBy(t, plan)
}

// filledBy does so with a history of a plan.
func filledBy(t *testing.T, p generate.Plan) world {
	t.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, pgtest.Fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	made := generate.New(p)
	got, err := collect.Run(ctx, s, made.Sources())
	if err != nil || got.Failed != 0 {
		t.Fatal(got, err)
	}
	r, err := recall.Open(ctx, s, filepath.Join(t.TempDir(), "index"))
	if err == nil {
		err = r.Follow(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	return world{made, s, tool.Karl{Recall: r, Store: s, Zone: time.UTC}}
}

// idle are words that ask and do not tell what is asked about.
var idle = strings.Fields(`a an and anyone are at before behind did do does
	each for from give how i it its of old on or that the them they this
	to was way were what when which who why with would had has have`)

// wordsOf is the words of a text, in small letters.
func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// request is a question as an agent would send it: its words that tell,
// with who and when taken out of them into their own fields.
func request(q generate.Question) tool.Request {
	said := slices.Clone(idle)
	req := tool.Request{All: q.Span.Subs}
	for _, who := range q.Span.Who {
		said = append(said, wordsOf(who.Name)...)
		req.Who = append(req.Who, who.Name)
	}
	if from := q.Span.From; !from.IsZero() {
		said = append(said, "back", "in")
		said = append(said, wordsOf(from.Format("January 2006"))...)
		req.From = from.Format(time.RFC3339)
		req.To = q.Span.To.Format(time.RFC3339)
	}
	drop := func(w string) bool { return slices.Contains(said, w) }
	words := slices.DeleteFunc(wordsOf(q.Words), drop)
	req.Find = strings.Join(words, " ")
	return req
}

// days are the dates of the events that answer a question.
func (w world) days(t *testing.T, q generate.Question) []string {
	t.Helper()
	var days []string
	for _, key := range q.Answers {
		sum := sha256.Sum256([]byte(key))
		ref := hex.EncodeToString(sum[:16])
		got, err := w.store.Refs(context.Background(), ref, 1)
		if err != nil || len(got) != 1 {
			t.Fatal(ref, err)
		}
		days = append(days, got[0].Time.Format("2006-01-02"))
	}
	return days
}

// holds says whether an answer has all the words a right one gives.
func holds(answer string, says []string) bool {
	lower := strings.ToLower(answer)
	return !slices.ContainsFunc(says, func(word string) bool {
		return !strings.Contains(lower, strings.ToLower(word))
	})
}

// owns says whether an answer says that something asked for is missing.
func owns(answer string) bool {
	return strings.Contains(answer, "no line here has: ") ||
		strings.Contains(answer, "nowhere: ") ||
		strings.Contains(answer, " (lacks ") || answer == "none"
}

// tally counts, for one kind of question, what its answers held.
type tally struct {
	asked, says, dated, owned, most, bytes int
}

// add counts one answer.
func (c *tally) add(answer string, q generate.Question, days []string) {
	c.asked++
	c.bytes += len(answer)
	c.most = max(c.most, len(answer))
	if len(q.Answers) == 0 {
		if owns(answer) {
			c.owned++
		}
		return
	}
	if holds(answer, q.Says) {
		c.says++
	}
	if slices.ContainsFunc(days, func(day string) bool {
		return strings.Contains(answer, day)
	}) {
		c.dated++
	}
}

// short are the kinds of question whose answer's words and date are known
// not to reach the text, and in how many. For one dated decision, filing
// stems to file, and lines about files are ranked above the decision.
var short = map[string]int{"decision-dated": 1}

// check holds a kind's counts to what is known.
func check(t *testing.T, kind string, c tally) {
	t.Logf("%-15s %d asked, says %d, dated %d, owned %d, bytes %d mean %d",
		kind, c.asked, c.says, c.dated, c.owned, c.most, c.bytes/c.asked)
	want := c.asked - short[kind]
	switch {
	case kind == "unsaid" && c.owned != c.asked:
		t.Errorf("%s: %d of %d say what is missing", kind, c.owned, c.asked)
	case kind != "unsaid" && (c.says != want || c.dated != want):
		t.Errorf("%s: says %d, dated %d of %d", kind, c.says, c.dated,
			c.asked)
	}
}

// TestAnswers asks every question and looks in the text for what a right
// answer says and when it was said.
//
//	tests: tool.Answer, recall.Find, collect.Run
//	behaviour: answers carry the answer's words and date within ceiling
//	ft:id=karl.tool.e2e.answers
//	ft:role=regression
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic;postgres;logs-telemetry-in-loop
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAnswers(t *testing.T) {
	w := filled(t)
	kinds := map[string]*tally{}
	var order []string
	for _, q := range w.made.Questions() {
		answer := tool.Answer(context.Background(), w.karl, request(q))
		if len(answer) > 1200 {
			t.Errorf("%d bytes: %q", len(answer), answer)
		}
		if kinds[q.Kind] == nil {
			kinds[q.Kind] = &tally{}
			order = append(order, q.Kind)
		}
		kinds[q.Kind].add(answer, q, w.days(t, q))
	}
	for _, kind := range order {
		check(t, kind, *kinds[kind])
	}
}

// TestWhoEdited asks, of each file a made agent edited, which calls of
// that tool named it, and looks for the edit's cite.
//
//	tests: tool.Answer, recall.Naming
//	behaviour: the call that edited a file is listed under its path
//	ft:id=karl.tool.e2e.who_edited
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestWhoEdited(t *testing.T) {
	w := filled(t)
	edits := 0
	for _, q := range w.made.Questions() {
		if q.Kind != "edit" {
			continue
		}
		edits++
		sum := sha256.Sum256([]byte(q.Answers[0]))
		cite := "#" + hex.EncodeToString(sum[:6])
		answer := tool.Answer(context.Background(), w.karl, tool.Request{
			File: q.Topic[0] + "/" + q.Topic[1] + ".txt",
			Tool: "edit_file"})
		if len(answer) > 1200 || !strings.Contains(answer, cite) {
			t.Errorf("%s not in %q", cite, answer)
		}
		t.Logf("%d bytes: %s", len(answer), answer)
	}
	if edits == 0 {
		t.Error("no edits to ask of")
	}
}

// TestWhoSaid asks, of a history with messages delivered mid-task, for the
// named person's words and for each delivery, and reads who each line says
// it is from.
//
//	tests: tool.Answer, recall.Find, stream.Sent
//	behaviour: a line is headed by who it is from, and by finds it
//	ft:id=karl.tool.e2e.who_said
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestWhoSaid(t *testing.T) {
	w := filledBy(t, generate.Plan{Seed: 1, Sessions: 12, Events: 600,
		Delivered: 4})
	w.karl.Person = "quill"
	truth := w.made.Delivered()
	lines := 0
	for _, request := range []tool.Request{
		{Who: []string{"quill"}},
		{Find: "task made", By: "agent"},
		{Find: "agent message from made"},
	} {
		answer := tool.Answer(context.Background(), w.karl, request)
		for key, from := range truth {
			sum := sha256.Sum256([]byte(key))
			cite := "#" + hex.EncodeToString(sum[:6]) + " "
			_, line, found := strings.Cut(answer, cite)
			if !found {
				continue
			}
			line, _, _ = strings.Cut(line, "«")
			lines++
			said := map[stream.Speaker]string{stream.Person: "quill to ",
				stream.Agent: "agent to ", stream.Harness: "harness to "}
			if !strings.Contains(line, said[from]) {
				t.Errorf("sent by %d: %q", from, line)
			}
		}
		if request.Who != nil &&
			(strings.Contains(answer, "agent to ") ||
				strings.Contains(answer, "harness to ")) {
			t.Errorf("not the person's: %q", answer)
		}
		t.Logf("%d bytes: %s", len(answer), answer)
	}
	if lines == 0 {
		t.Error("no delivered message in any answer")
	}
}
