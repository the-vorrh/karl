// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// TestFind checks a line for each moment: cite, date, who and the words.
//
//	tests: Answer, question.listing, question.entryOf
//	behaviour: every line has a cite, a date, who said it and quoted words
//	ft:id=karl.tool.find
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestFind(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	a := s.put("ada", "a1", said("the schema is ready"))
	b := s.put("", "1f0c2e9a-x", turn(vulturev1.Role_ROLE_USER,
		"ship the schema"))
	c := s.put("bo", "b1", call("Bash", `{"command":"schema up"}`, "1"))
	m.finds(answer(line(a), line(b), line(c)))
	got := ask(t, k, `{"find":"schema"}`)
	want(t, got, findMost,
		short(a)+" 2031-02-01 14:03 ada «the schema is ready»\n",
		short(b)+" 2031-02-01 14:04 person to claude 1f0c2e9a «ship",
		short(c)+" 2031-02-01 14:05 bo Bash «schema up»", "!narrow")
}

// TestTooMany checks that past what is given, only narrowings that divide
// are offered, each as fields to send.
//
//	tests: question.offers, recall.Answer
//	behaviour: gives the best three and only offers that divide the matches
//	anti-test of: TestFind
//	ft:id=karl.tool.too_many
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestTooMany(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	var found []recall.Found
	for range listed {
		found = append(found, line(s.put("ada", "a", said("schema"))))
	}
	m.finds(narrowing(answer(found...), 40))
	got := ask(t, k, `{"find":"schema"}`)
	want(t, got, findMost, "39 moments, 40 events. narrow with:",
		`{"who":["ada"]} 38`, `{"who":["bo"]} 1`,
		`{"from":"2031-03","to":"2031-03"} 2`, `!"2031-02"`, `!claude"`)
	if n := strings.Count(got, "«"); n != best {
		t.Errorf("%d lines", n)
	}
}

// lacking is a case of the words lines lack, and what is said of them.
type lacking struct {
	// lines are what each of two lines lacks.
	lines [2][]string
	// absent are the words on no line anywhere.
	absent []string
	// head is what is said once, and first and second on the lines.
	head, first, second string
}

// lackings cover each way a word can be missing.
var lackings = []lacking{
	{},
	{[2][]string{nil, {"ropewalk"}}, nil, "", "", " (lacks ropewalk)"},
	{[2][]string{{"ribbons"}, {"ribbons"}}, nil,
		"no line here has: ribbons", "", ""},
	{[2][]string{{"days"}, {"days"}}, []string{"days"},
		"nowhere: days", "", ""},
	{[2][]string{{"a", "b", "c"}, {"a", "c"}}, []string{"c"},
		"no line here has: a; nowhere: c", " (lacks b)", ""},
}

// TestMissing checks where each missing word is said.
//
//	tests: missing, overall
//	behaviour: says a word once if no line has it, else on lines without it
//	ft:id=karl.tool.missing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestMissing(t *testing.T) {
	t.Parallel()
	for _, c := range lackings {
		shown := []recall.Found{{Lacks: c.lines[0]}, {Lacks: c.lines[1]}}
		head, lines := missing(shown, c.absent)
		got := strings.Join(head, "")
		if got != c.head || lines[0] != c.first || lines[1] != c.second {
			t.Errorf("%v: %q %q", c.lines, got, lines)
		}
	}
}

// TestRepeats checks what a line says of its copies and its moment.
//
//	tests: question.copies, here
//	behaviour: a line says how many copies there are and cites some
//	ft:id=karl.tool.repeats
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestFind
//	added: 2026-12-22
func TestRepeats(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	f := line(s.put("ada", "a", said("schema notice")))
	f.Matches, f.More = 3, 4
	f.Also = []recall.Said{{Ref: "abcdefabcdef00", Time: day(1500)},
		{Ref: "123456123456ff"}, {Ref: "ffffffffffffff"}}
	m.finds(answer(f))
	want(t, ask(t, k, `{"find":"schema"}`), findMost,
		"» [3 matching here] +7 copies: #abcdefabcdef 2031-02-02, "+
			"#123456123456 undated, …")
}

// TestLatest checks that an empty find with a time asks recall for the
// latest, of every kind when all is asked for.
//
//	tests: question.find, everyKind
//	behaviour: asks for the latest, of every kind with all
//	ft:id=karl.tool.latest
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestTooMany
//	added: 2026-12-22
func TestLatest(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	var spans []stream.Span
	any := gomock.Any()
	m.recall.EXPECT().Find(any, "", any, listed).Times(2).DoAndReturn(
		func(_ context.Context, _ string, span stream.Span, _ int) (
			recall.Answer, error) {
			spans = append(spans, span)
			s := &shelf{}
			return answer(line(s.put("bo", "b", said("done")))), nil
		})
	m.store.EXPECT().Latest(any, any, any).AnyTimes().
		Return(nil, store.Tally{}, nil)
	ask(t, k, `{"who":["BO"],"by":"agent"}`)
	want(t, ask(t, k, `{"who":["bo"],"all":true}`), findMost, "bo «done»")
	if len(spans[0].Kinds) != 0 || !slices.Equal(spans[0].Said, agentSaid) ||
		spans[0].Who[0].Name != "bo" || !spans[1].Subs ||
		!slices.Contains(spans[1].Kinds, stream.Result) {
		t.Errorf("asked %+v", spans)
	}
}

// refused are requests that cannot be answered, and a word of the reason.
var refused = map[string]string{
	`{}`:                                "find",
	`{"find":"  "}`:                     "find",
	`{"all":true}`:                      "find",
	`{"pull":"#1","find":"x"}`:          "alone",
	`{"pull":"#1","by":"agent"}`:        "alone",
	`{"find":"x","around":3}`:           "around goes with pull",
	`{"pull":"x","around":-1}`:          "negative",
	`{"file":"a.go","find":"x"}`:        "file goes with",
	`{"find":"x","tool":"Edit"}`:        "tool goes with file",
	`{"from":"yesterday"}`:              "use 2024-03-05",
	`{"to":"2024-13"}`:                  "bad time",
	`{"from":"0001-01-01"}`:             "bad time",
	`{"from":"2031-03","to":"2031-02"}`: "not after",
	`{"find":"x","by":"machine"}`:       "person",
	`{"who":["dax"]}`:                   `no name or session "dax". closest names: ada, bo`,
	`{"pull":"#zz"}`:                    "not a cite",
}

// TestRefused checks that a bad request gets one short line.
//
//	tests: read, check, question.moment, unknown
//	behaviour: a bad request gets one line saying what would work
//	ft:id=karl.tool.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestRefused(t *testing.T) {
	t.Parallel()
	_, k := mocked(t)
	for request, word := range refused {
		want(t, ask(t, k, request), helpMost, word, "!\n")
	}
	long := `{"from":"` + strings.Repeat("9", 5000) + `"}`
	want(t, ask(t, k, long), helpMost, "bad time", "!\n")
}

// TestFailures checks that a failing or damaged read is one short line.
//
//	tests: Answer
//	behaviour: a failure or damage is one short line, never a half answer
//	ft:id=karl.tool.failures
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestFailures(t *testing.T) {
	t.Parallel()
	for err, word := range map[error]string{
		errors.New("down\n" + strings.Repeat("x", 900)): "karl failed: down",
		store.ErrDamaged: "damaged",
	} {
		m, k := mocked(t)
		any := gomock.Any()
		m.recall.EXPECT().Find(any, any, any, any).
			Return(recall.Answer{}, err)
		m.store.EXPECT().Refs(any, any, any).Return(nil, err)
		want(t, ask(t, k, `{"find":"x"}`), helpMost, word, "!\n")
		want(t, ask(t, k, `{"pull":"#1f"}`), helpMost, word, "!\n")
	}
}

// nothingCases are requests with no matches, and their answers.
var nothingCases = map[string]string{
	`{"find":"zebra"}`: "none",
	`{"who":["bo"],"from":"2031-03"}`: "none then. nearest: " +
		"2031-02-01 before",
	`{"to":"2031-01"}`: "none then. nearest: 2031-02-03 after",
	`{"find":"schema","from":"2030-01","to":"2030-02"}`: "none then. " +
		"matches in 2031-02",
	`{"find":"schema","from":"2030"}`: "none then. matches in 2031-02",
	`{"find":"schema","from":"2031-02-09"}`: "none then. matches in " +
		"2031-02",
}

// TestNothing checks the short answers, with dates when those help.
//
//	tests: question.nothing, question.months, question.dates
//	behaviour: says none, with the nearest dates when a time was asked for
//	ft:id=karl.tool.nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestNothing(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	any := gomock.Any()
	tallied := recall.Answer{Tally: store.Tally{
		Months: []store.Count{{Value: "2031-02", N: 3}}}}
	m.recall.EXPECT().Find(any, any, any, 0).AnyTimes().Return(tallied, nil)
	m.recall.EXPECT().Find(any, any, any, listed).AnyTimes().
		Return(recall.Answer{}, nil)
	before, after := &store.Stored{Time: day(0)},
		&store.Stored{Time: day(2 * 24 * 60)}
	m.store.EXPECT().Nearest(any, any, any).AnyTimes().
		Return(before, after, nil)
	for request, answered := range nothingCases {
		got := ask(t, k, request)
		if got != answered || len(got) > nothingMost {
			t.Errorf("%s gave %q", request, got)
		}
	}
}

// TestAccount checks that beside lines all says what a time leaves out and
// nothing of what could not be read, and that damage is always said.
//
//	tests: question.left, unsearched
//	behaviour: says what has no time, and casts no doubt on the lines
//	ft:id=karl.tool.account
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestNothing
//	added: 2026-12-22
func TestAccount(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	a := answer(line((&shelf{}).put("ada", "a", said("schema"))))
	a.Damaged = 2
	m.finds(a)
	any := gomock.Any()
	m.gaps = recall.Gaps{N: 5, Refs: []string{"aaaabbbbcccc"}}
	tally := store.Tally{Undated: 4}
	m.store.EXPECT().Latest(any, any, any).AnyTimes().
		Return(nil, tally, nil)
	want(t, ask(t, k, `{"find":"schema","all":true,"from":"2031"}`), findMost,
		"2 damaged events were not searched", "4 undated left out",
		"!unreadable", "!#aaaabbbbcccc")
	want(t, ask(t, k, `{"find":"schema"}`), findMost,
		"2 damaged events were not searched", "!undated")
}

// TestDays checks what a day means where clocks move.
//
//	tests: question.moment, question.date
//	behaviour: a day runs from midnight to midnight in the zone given
//	ft:id=karl.tool.days
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestNothing
//	added: 2026-12-22
func TestDays(t *testing.T) {
	t.Parallel()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	q := &question{zone: zone,
		req: Request{From: "2031-03-09", To: "2031-03-09"}}
	if err := q.when(); err != nil {
		t.Fatal(err)
	}
	// The clocks there go forward that day, which is an hour short.
	if q.span.To.Sub(q.span.From) != 23*time.Hour ||
		q.date(q.span.From) != "2031-03-09 00:00" {
		t.Errorf("%v to %v", q.span.From, q.span.To)
	}
}

// TestDescribed checks that the tool can be told to an agent in few bytes,
// and that the schema is the request.
//
//	tests: Description, Schema, Request
//	behaviour: description and schema fit and name every field there is
//	ft:id=karl.tool.described
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-22
func TestDescribed(t *testing.T) {
	t.Parallel()
	if n := len(Description) + len(Schema); n > 800 {
		t.Errorf("%d bytes", n)
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal([]byte(Schema), &schema); err != nil {
		t.Fatal(err)
	}
	fields := reflect.TypeFor[Request]()
	for i := range fields.NumField() {
		name, _, _ := strings.Cut(fields.Field(i).Tag.Get("json"), ",")
		if schema.Properties[name] == nil ||
			!strings.Contains(Description, name) {
			t.Errorf("%s is not told of", name)
		}
	}
	if len(schema.Properties) != fields.NumField() {
		t.Errorf("schema has %d", len(schema.Properties))
	}
}

// TestWarnsOfRereading asks each way while part of the index is being
// reread, with a line to give and with none, and with a skipped count that
// leaves no room beside the warning.
//
//	tests: warned, terse, question.listing, question.file
//	behaviour: every answer warns, first after its lines, within its limit
//	ft:id=karl.tool.warns_of_rereading
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestNothing
//	added: 2026-12-23
func TestWarnsOfRereading(t *testing.T) {
	t.Parallel()
	line := store.Stored{ID: 1, Ref: strings.Repeat("a", 32),
		Time:  day(0),
		Event: turn(vulturev1.Role_ROLE_USER, "otter")}
	found := recall.Found{Stored: line, Snippet: "otter", Matches: 1}
	for name, c := range map[string]struct {
		find    recall.Answer
		named   recall.Naming
		request string
		first   string
	}{
		"lines": {request: `{"find":"otter"}`,
			find: recall.Answer{Found: []recall.Found{found},
				Total: 1, Helpers: 2, Rereading: true}},
		"none": {request: `{"find":"otter"}`, first: "none",
			find: recall.Answer{Rereading: true, Helpers: 2,
				Damaged: 1_000_000_000}},
		"latest": {request: `{"who":["ada"]}`, first: "none",
			find: recall.Answer{Rereading: true}},
		"calls": {request: `{"file":"a.go"}`,
			named: recall.Naming{Calls: []recall.Call{{Stored: line}},
				Total: 1, Rereading: true}},
		"no calls": {request: `{"file":"a.go"}`, first: "no call",
			named: recall.Naming{Rereading: true, Behind: true}},
	} {
		m, k := mocked(t)
		m.finds(c.find)
		m.recall.EXPECT().Naming(gomock.Any(), gomock.Any(),
			gomock.Any(), gomock.Any()).AnyTimes().Return(c.named, nil)
		got := ask(t, k, c.request)
		warnedOnce(t, name, got, c.first)
	}
}

// warnedOnce checks that an answer warns once, after a line that begins as
// said, and that a short answer is within its limit.
func warnedOnce(t *testing.T, name, got, first string) {
	t.Helper()
	before, after, found := strings.Cut(got, "\n"+rereading)
	if !found || strings.Contains(after, rereading) ||
		!strings.HasPrefix(got, first) {
		t.Errorf("%s: %q", name, got)
	}
	// Nothing that trails the lines comes before the warning.
	if strings.Contains(before, "left out") {
		t.Errorf("%s: warned after what trails: %q", name, got)
	}
	if first != "" && len(got) > helpMost {
		t.Errorf("%s: %d bytes", name, len(got))
	}
}
