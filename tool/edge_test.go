// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/tool/toolmock"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// errDown is a made up failure.
var errDown = errors.New("made up failure")

// failing are requests that each reach a different read of the store.
var failing = []string{
	`{"find":"x","from":"2031"}`,
	`{"find":"x","all":true,"who":["ada"]}`,
	`{"who":["ada"],"from":"2031"}`,
	`{"who":["ada"],"to":"2031"}`,
	`{"file":"a.go"}`,
	`{"file":"a.go","all":true}`,
	`{"pull":"#1f"}`,
	`{"pull":"1f0c2e9a:1"}`,
	`{"pull":"claude:a1"}`,
}

// TestStoreFails checks that each read that can fail makes the answer a
// failure, never a shorter answer.
//
//	tests: Answer, question.account, question.months, question.dates
//	behaviour: any failing read of the store fails the whole answer
//	ft:id=karl.tool.store_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestStoreFails(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	any := gomock.Any()
	m.recall.EXPECT().Find(any, any, any, listed).AnyTimes().
		Return(recall.Answer{}, nil)
	m.recall.EXPECT().Find(any, any, any, 0).AnyTimes().
		Return(recall.Answer{}, errDown)
	m.store.EXPECT().Latest(any, any, any).AnyTimes().
		Return(nil, store.Tally{}, errDown)
	m.store.EXPECT().Nearest(any, any, any).AnyTimes().
		Return(nil, nil, errDown)
	m.store.EXPECT().Refs(any, any, any).AnyTimes().Return(nil, errDown)
	m.recall.EXPECT().Naming(any, any, any, any).AnyTimes().
		Return(recall.Naming{}, nil)
	m.gapsErr = errDown
	m.store.EXPECT().Cited(any, any).AnyTimes().Return(nil, errDown)
	m.store.EXPECT().Span(any, any, any).AnyTimes().Return(nil, errDown)
	for _, request := range failing {
		want(t, ask(t, k, request), helpMost, "karl failed: made up")
	}
}

// TestNamesFail checks the two other ways naming who can go wrong.
//
//	tests: question.parties, unknown
//	behaviour: too many names, or none known, is said plainly
//	ft:id=karl.tool.names_fail
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestNamesFail(t *testing.T) {
	t.Parallel()
	_, k := mocked(t)
	many := `{"who":["ada"` + strings.Repeat(`,"ada"`, whoMost) + `]}`
	want(t, ask(t, k, many), helpMost, "at most 20")
	c := gomock.NewController(t)
	empty, broken := toolmock.NewMockStore(c), toolmock.NewMockStore(c)
	empty.EXPECT().Names(gomock.Any()).Return(nil, nil)
	empty.EXPECT().Identify(gomock.Any(), "ada").Return(nil, nil)
	broken.EXPECT().Names(gomock.Any()).Return(nil, errDown)
	want(t, ask(t, Karl{Store: empty}, `{"who":["ada"]}`), helpMost,
		"knows no names")
	want(t, ask(t, Karl{Store: broken}, `{"who":["ada"]}`), helpMost,
		"karl failed")
}

// TestAroundFails checks that a failure reading neighbours, or further
// into a session, fails the pull.
//
//	tests: pulling.widen, question.after, pulling.event
//	behaviour: a pull fails rather than stop early when a read fails
//	ft:id=karl.tool.around_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestAroundFails(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	e := s.put("ada", "a1", said("x"))
	any := gomock.Any()
	m.store.EXPECT().Around(any, any, any).AnyTimes().Return(nil, errDown)
	m.store.EXPECT().Refs(any, any, any).AnyTimes().DoAndReturn(s.refs)
	m.store.EXPECT().Span(any, any, any).AnyTimes().DoAndReturn(s.span)
	want(t, ask(t, k, `{"pull":"`+short(e)+`","around":2}`), helpMost,
		"karl failed")
	want(t, ask(t, k, `{"pull":"claude:a1"}`), helpMost, "karl failed")
}

// TestTight checks that when there is no room, lines keep their cite and
// date and their notes are made brief.
//
//	tests: sheet.render, briefly, question.copies
//	behaviour: under pressure notes shorten, and cite and date stay
//	ft:id=karl.tool.tight
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestFind
//	added: 2026-12-22
func TestTight(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	long := strings.Repeat("w", 20)
	// words are many long ones, those of one line unlike another's.
	words := func(of string) []string {
		var all []string
		for i := range wordsMost {
			all = append(all, of+strconv.Itoa(i)+long)
		}
		return all
	}
	shared, nowhere := words("s"), words("n")
	var found []recall.Found
	for i := range listed {
		f := line(s.put(long, "a1", call(long, `{"a":"schema"}`, "1")),
			slices.Concat(shared, nowhere, words(strconv.Itoa(i)))...)
		f.Matches, f.More = 9, 9999999
		f.Also = []recall.Said{{Ref: f.Ref}, {Ref: f.Ref}}
		found = append(found, f)
	}
	a := narrowing(answer(found...), 99)
	a.Absent = nowhere
	m.finds(a)
	got := ask(t, k, `{"find":"schema"}`)
	want(t, got, findMost, "(lacks some)", "+10000001 copies", "!copies: #")
	if n := strings.Count(got, "2031-02-01"); n != best {
		t.Errorf("%d dated lines: %q", n, got)
	}
}

// TestElsewhere checks what changes with the zone and with a tally that
// cannot divide, and what a header says of an unusual event.
//
//	tests: question.offers, question.header, sortOf, question.holder
//	behaviour: marks months inexact off UTC and names odd events
//	ft:id=karl.tool.elsewhere
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestTooMany
//	added: 2026-12-22
func TestElsewhere(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	k.Zone = time.FixedZone("z", 3600)
	s := &shelf{}
	a := narrowing(answer(line(s.put("ada", "a", said("schema")))), 9)
	m.finds(a)
	want(t, ask(t, k, `{"find":"schema"}`), findMost, `} ~2`)
	a.Tally = store.Tally{Months: []store.Count{{Value: "2031-02", N: 9}}}
	m2, k2 := mocked(t)
	m2.finds(a)
	want(t, ask(t, k2, `{"find":"schema"}`), findMost, "a rarer word")
	failed := result("boom", "1")
	failed.GetResult().SetError(true)
	failed.GetResult().SetExitCode(2)
	e := s.put("ada", "a1", failed)
	s.events[1].Medium, s.events[1].Held = "irc", e.Held
	bare := s.put("ada", "a1", &vulturev1.Event{})
	m.over(s)
	want(t, ask(t, k, `{"pull":"`+short(e)+`"}`), pullMost,
		"ada result failed exit 2 via irc · claude:a1\n| boom")
	want(t, ask(t, k, `{"pull":"`+short(bare)+`"}`), pullMost,
		"ada nothing · claude:a1")
}

// TestDamagedCalls checks that calls that cannot be read are counted.
//
//	tests: question.short
//	behaviour: says how many events could not be read
//	ft:id=karl.tool.damaged_calls
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestFile
//	added: 2026-12-22
func TestDamagedCalls(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	any := gomock.Any()
	m.recall.EXPECT().Naming(any, any, any, any).
		Return(recall.Naming{Damaged: 2}, nil)
	want(t, ask(t, k, `{"file":"a.go"}`), nothingMost,
		"no call on a.go; skipped 2 damaged")
}

// TestWordless checks a line for an event with no words, and a time with
// nothing anywhere near it.
//
//	tests: entry.quoted, question.dates
//	behaviour: a wordless event is a bare line, and no dates are invented
//	ft:id=karl.tool.wordless
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestNothing
//	added: 2026-12-22
func TestWordless(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	e := (&shelf{}).put("ada", "a", &vulturev1.Event{})
	any := gomock.Any()
	m.recall.EXPECT().Find(any, "", any, listed).
		Return(answer(line(e)), nil)
	m.recall.EXPECT().Find(any, "", any, listed).
		Return(recall.Answer{}, nil)
	m.store.EXPECT().Nearest(any, any, any).AnyTimes().
		Return(nil, nil, nil)
	got := ask(t, k, `{"who":["ada"]}`)
	if got != short(e)+" 2031-02-01 14:03 ada" {
		t.Errorf("got %q", got)
	}
	want(t, ask(t, k, `{"from":"2030","to":"2030"}`), nothingMost, "none",
		"!nearest")
}

// TestDamagedPull checks that a pull says what it could not read, and that
// a damaged event is not said to be missing.
//
//	tests: pulling.note, question.lookUp, pulling.page, question.account
//	behaviour: damage is said in a pull and never passed off as absence
//	ft:id=karl.tool.damaged_pull
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPullRefused
//	added: 2026-12-23
func TestDamagedPull(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	e := s.put("ada", "a1", said("sound"))
	bad := &store.Damage{IDs: []int64{9}}
	any := gomock.Any()
	m.store.EXPECT().Span(any, any, any).Return(s.events, bad)
	m.store.EXPECT().Around(any, any, any).AnyTimes().Return(nil, nil)
	m.store.EXPECT().Cited(any, any).Return(nil, bad)
	m.store.EXPECT().Refs(any, e.Ref[:citeHex], any).Return(nil, bad)
	want(t, ask(t, k, `{"pull":"claude:a1"}`), pullMost, "| sound",
		"1 event unreadable: this may be incomplete")
	for _, pull := range []string{short(e), "1f0c2e9a:1"} {
		want(t, ask(t, k, `{"pull":"`+pull+`"}`), helpMost, "damaged",
			"!no event")
	}
	m.recall.EXPECT().Find(any, any, any, any).
		Return(answer(line(e)), nil)
	m.store.EXPECT().Latest(any, any, any).Return(nil, store.Tally{}, bad)
	want(t, ask(t, k, `{"find":"x","all":true,"from":"2031"}`), findMost,
		"«sound»",
		"!failed")
}
