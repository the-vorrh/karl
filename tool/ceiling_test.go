// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
	"pgregory.net/rapid"
)

// labels are names and tool names, some hostile. NM marks them.
var labels = []string{"", "ada", "NM «x»\nNM", "NM\x1b[1mNM",
	strings.Repeat("NM\u202e", 40), `NM"}],"all":true`,
	strings.Repeat("\x01", 9), strings.Repeat("é", 90)}

// drawLabel draws one.
func drawLabel(t *rapid.T, what string) string {
	return rapid.SampledFrom(labels).Draw(t, what)
}

// drawEvent draws an event whose recalled words hold ZQ.
func drawEvent(t *rapid.T) *vulturev1.Event {
	text := "ZQ " + drawText(t, "text") + " ZQ"
	switch rapid.IntRange(0, 3).Draw(t, "sort") {
	case 0:
		return call(drawLabel(t, "tool"), `{"k":"`+text+`"}`, "1")
	case 1:
		return result(text, "1")
	case 2:
		return turn(vulturev1.Role_ROLE_USER, text)
	}
	return said(text)
}

// drawFound draws a line with all that can hang off one.
func drawFound(t *rapid.T, s *shelf) recall.Found {
	stored := s.put(drawLabel(t, "name"), "s", drawEvent(t))
	words := rapid.SliceOfN(rapid.SampledFrom(labels[1:]), 0, 9)
	f := recall.Found{Stored: stored, Matched: []string{"zq"},
		Lacks:   words.Draw(t, "lacks"),
		Matches: rapid.IntRange(1, 99999).Draw(t, "here"),
		More:    rapid.IntRange(0, 99999).Draw(t, "more")}
	for range rapid.IntRange(0, 4).Draw(t, "also") {
		f.Also = append(f.Also,
			recall.Said{Ref: stored.Ref, Time: stored.Time})
	}
	return f
}

// drawAnswer draws what recall might give.
func drawAnswer(t *rapid.T, s *shelf) recall.Answer {
	a := recall.Answer{Damaged: rapid.IntRange(0, 9999).Draw(t, "lost"),
		Rereading: rapid.Bool().Draw(t, "rereading"),
		Helpers:   rapid.IntRange(0, 1<<40).Draw(t, "helpers")}
	for range rapid.IntRange(0, listed).Draw(t, "lines") {
		a.Found = append(a.Found, drawFound(t, s))
	}
	a.Total, a.Moments = 99999999, 88888888
	a.Absent = []string{drawLabel(t, "absent"), drawLabel(t, "absent2")}
	counts := func(what string) []store.Count {
		var all []store.Count
		for range rapid.IntRange(0, 9).Draw(t, what+"s") {
			all = append(all, store.Count{Value: drawLabel(t, what), N: 9})
		}
		return all
	}
	if rapid.Bool().Draw(t, "more") {
		a.Tally = store.Tally{Who: counts("who"), Months: counts("month")}
	}
	return a
}

// drawNaming draws what recall might know of a path.
func drawNaming(t *rapid.T, calls []store.Stored) recall.Naming {
	counts := func(what string) []store.Count {
		var all []store.Count
		for range rapid.IntRange(0, 9).Draw(t, what+"s") {
			c := store.Count{Value: drawLabel(t, what), N: 1 << 40}
			all = append(all, c)
		}
		return all
	}
	most := rapid.SampledFrom([]int{0, 1, 1 << 40})
	n := recall.Naming{Total: most.Draw(t, "total"),
		Tools: counts("tool"), Unsure: counts("unsure"),
		Placed: most.Draw(t, "placed"), Undated: most.Draw(t, "undated"),
		Damaged:   most.Draw(t, "damaged"),
		Behind:    rapid.Bool().Draw(t, "behind"),
		Rereading: rapid.Bool().Draw(t, "rereading"),
		Tally:     store.Tally{Who: counts("by"), Months: counts("in")}}
	n.Mentions = most.Draw(t, "mentions")
	if n.Total > 0 {
		for i, c := range calls[:min(len(calls), filed)] {
			one := recall.Call{Stored: c, Mention: i%2 == 0}
			n.Calls = append(n.Calls, one)
		}
	}
	return n
}

// drawRequest draws a request of any sort.
func drawRequest(t *rapid.T, s *shelf) Request {
	req := Request{All: rapid.Bool().Draw(t, "all"),
		From: rapid.SampledFrom([]string{"", "2031"}).Draw(t, "from")}
	switch rapid.IntRange(0, 3).Draw(t, "move") {
	case 0:
		req.Find = drawLabel(t, "find") + " words"
	case 1:
		req.Who = []string{"ada"}
	case 2:
		req.File = "go.mod" + drawLabel(t, "file")
		if rapid.Bool().Draw(t, "tooled") {
			req.Tool = drawLabel(t, "asked")
		}
	default:
		if len(s.events) > 0 {
			e := rapid.SampledFrom(s.events).Draw(t, "pulled")
			return Request{Pull: short(e),
				Around: rapid.IntRange(0, 9).Draw(t, "around")}
		}
		req.From = "soon" + drawLabel(t, "junk")
	}
	return req
}

// quotation is recalled words on a listing line.
var quotation = regexp.MustCompile(`«[^«»]*»`)

// dated is the start of a listing line.
var dated = regexp.MustCompile(`^#[0-9a-f]+ (\d{4}-\d\d-\d\d|undated) `)

// clear checks one line of an answer to a find: nothing in it steers a
// terminal, recalled words are only inside quotes, and a cite has a date.
func clear(line string, pulled bool) bool {
	for _, r := range line {
		format := unicode.Is(unicode.Cf, r) && r != '\u200d'
		if unicode.IsControl(r) || format || r == '\u2028' {
			return false
		}
	}
	if pulled {
		return strings.HasPrefix(line, "| ") || !strings.Contains(line, "ZQ")
	}
	if strings.HasPrefix(line, "#") && !dated.MatchString(line) {
		return false
	}
	return !strings.Contains(quotation.ReplaceAllString(line, ""), "ZQ")
}

// ceiling is the most bytes an answer to a request may take.
func ceiling(req Request, answer string) int {
	switch {
	case req.Pull != "":
		return pullMost
	case strings.HasPrefix(answer, "none then"),
		strings.HasPrefix(answer, "none") && strings.Contains(answer, "\n"),
		req.File != "" && strings.HasPrefix(answer, "no "):
		return helpMost
	case strings.HasPrefix(answer, "none"):
		return nothingMost
	case !strings.Contains(answer, "\n") && !strings.HasPrefix(answer, "#"):
		return helpMost
	}
	return req.Most()
}

// drawn has the mocks answer with drawn things.
func drawn(t *rapid.T, m *mocks, s *shelf) {
	any := gomock.Any()
	a := drawAnswer(t, s)
	m.recall.EXPECT().Find(any, any, any, any).AnyTimes().Return(a, nil)
	m.told = a
	var calls []store.Stored
	for _, f := range a.Found {
		f.Event = call(drawLabel(t, "tool"), `{"p":"go.mod ZQ"}`, "1")
		calls = append(calls, f.Stored)
	}
	m.recall.EXPECT().Naming(any, any, any, any).AnyTimes().
		Return(drawNaming(t, calls), nil)
	m.gaps = recall.Gaps{N: rapid.IntRange(0, 1<<40).Draw(t, "gaps"),
		Refs: []string{strings.Repeat("a", 32), strings.Repeat("b", 32)}}
	m.store.EXPECT().Latest(any, any, any).AnyTimes().Return(calls,
		store.Tally{Undated: 1 << 40}, nil)
	m.store.EXPECT().Nearest(any, any, any).AnyTimes().
		Return(&store.Stored{Time: day(0)}, &store.Stored{Time: day(9)}, nil)
	m.over(s)
}

// TestCeilings asks random things of hostile data: every answer keeps its
// ceiling, its quotes and its dates.
//
//	tests: Answer, sheet.render, pulling.page
//	behaviour: every answer is in its ceiling, quoted and dated
//	ft:id=karl.tool.ceilings
//	ft:role=property
//	ft:inputs=seeded-rng
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestTight
//	added: 2026-12-22
func TestCeilings(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		m, k := mocked(rt)
		s := &shelf{}
		drawn(rt, m, s)
		for range 4 {
			req := drawRequest(rt, s)
			got := Answer(t.Context(), k, req)
			if len(got) > ceiling(req, got) || got == "" ||
				!utf8.ValidString(got) {
				rt.Fatalf("%+v: %d bytes: %q", req, len(got), got)
			}
			for line := range strings.SplitSeq(got, "\n") {
				if !clear(line, req.Pull != "") {
					rt.Fatalf("%+v: %q in %q", req, line, got)
				}
			}
		}
	})
}
