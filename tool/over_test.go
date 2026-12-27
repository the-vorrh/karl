// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/recall"
)

// talked is a time told in so many stretches, each of some turns.
func talked(stretches, turns int) recall.Answer {
	s := &shelf{}
	a := recall.Answer{Total: stretches * turns, Moments: stretches}
	for i := range stretches {
		f := line(s.put("ada", "a", asked(fmt.Sprintf(
			"stretch %d: %s", i, strings.Repeat("made up words ", 20)))))
		f.Matches, f.First = turns, f.Time
		f.Last = f.Time.Add(9 * time.Minute)
		a.Found = append(a.Found, f)
	}
	return a
}

// TestATimeIsTold asks for a time with no words to look for.
//
//	tests: question.over, question.closer, Request.Most
//	behaviour: gives a line for each stretch, and says how to read one
//	ft:id=karl.tool.over.told
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestATimeWithWordsIsSearched
//	added: 2026-12-24
func TestATimeIsTold(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	m.told = talked(stretchesMost, 4)
	got := ask(t, k, `{"who":["ada"],"from":"2031-02","to":"2031-02"}`)
	want(t, got, overMost, "«stretch 0:", "«stretch 11:",
		" [4 said, to 14:12]", "48 turns.", `"topic":1}`, "!left out")
	if n := strings.Count(got, "#"); n != stretchesMost+1 {
		t.Errorf("%d cites in %q", n, got)
	}
	m.told.Moments += 3
	want(t, ask(t, k, `{"from":"2031-02"}`), overMost,
		"with 3 shorter stretches left out")
	m.told = talked(2, 1)
	want(t, ask(t, k, `{"from":"2031-02"}`), overMost, "2 turns",
		"!said, to", "!topic")
}

// TestATimeWithWordsIsSearched asks for what is not a time alone.
//
//	tests: Request.told, Request.Before
//	behaviour: words, a file, all, and no start are not a time told
//	anti-test of: TestATimeIsTold
//	ft:id=karl.tool.over.not_told
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestATimeWithWordsIsSearched(t *testing.T) {
	t.Parallel()
	for _, req := range []Request{
		{From: "2031", Find: "x"}, {From: "2031", File: "x"},
		{From: "2031", All: true}, {To: "2031"}, {Who: []string{"ada"}},
	} {
		if req.told() || req.Most() != findMost {
			t.Errorf("%+v is taken as a time told", req)
		}
	}
	noon := time.Date(2031, 2, 1, 12, 0, 0, 0, time.UTC)
	for to, before := range map[string]bool{
		"2031-01": true, "2031-02-01 12:00": true, "2031-02-01": false,
		"": false, "soon": false,
	} {
		if (Request{To: to}).Before(noon, nil) != before {
			t.Errorf("to %q: not %v", to, before)
		}
	}
}
