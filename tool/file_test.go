// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"testing"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

// calling is a shelf of calls that name one file.
func calling() *shelf {
	s := &shelf{}
	s.put("ada", "a1", call("Write", `{"path":"a/go.mod","n":[1]}`, "1"))
	s.put("bo", "b1", call("Bash", `{"cmd":["cat","go.mod"]}`, "2"))
	return s
}

// asking is what recall was asked about a path.
type asking struct {
	recall.Asked
	span stream.Span
}

// naming has recall answer every path one way, and have some unreadable
// parts. It gives what recall was asked.
func (m *mocks) naming(got recall.Naming, parts int) *asking {
	var asked asking
	any := gomock.Any()
	m.recall.EXPECT().Naming(any, any, any, filed).AnyTimes().
		DoAndReturn(func(_ context.Context, what recall.Asked,
			span stream.Span, _ int) (recall.Naming, error) {
			asked = asking{what, span}
			return got, nil
		})
	if parts > 0 {
		m.gaps = recall.Gaps{N: parts, Refs: []string{"aaaabbbbcccc"}}
	}
	return &asked
}

// both is a naming of the two calls among more.
func both(s *shelf) recall.Naming {
	return recall.Naming{
		Calls: []recall.Call{{Stored: s.events[1]},
			{Stored: s.events[0]}},
		Total: 9,
		Tools: []store.Count{{Value: "Write", N: 5},
			{Value: "Bash", N: 4}},
		Tally: store.Tally{
			Who: []store.Count{{Value: "ada", N: 5},
				{Value: "bo", N: 4}},
			Months: []store.Count{{Value: "2031-02", N: 9}},
		},
		Placed: 2,
	}
}

// TestFile checks the calls that acted on a file: how many, by which tools,
// each with who and when, and how to narrow. Subagents are asked for.
//
//	tests: question.file, question.headed, byTool
//	behaviour: lists the calls recall gives, counted and narrowable
//	ft:id=karl.tool.file
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestFile(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := calling()
	asked := m.naming(both(s), 0)
	got := ask(t, k, `{"file":"./go.mod","who":["ada"]}`)
	want(t, got, findMost, "9 calls on ./go.mod, newest first:\n"+
		"by tool: Write 5, Bash 4 (add \"tool\")\n"+
		"2 wrote it in part, placed by their directory\n"+
		short(s.events[1])+" 2031-02-01 14:04 bo Bash «cat go.mod»\n"+
		short(s.events[0])+" 2031-02-01 14:03 ada Write «1 a/go.mod»\n"+
		`{"who":["ada"]} 5`+"\n"+`{"who":["bo"]} 4`, "!unreadable",
		"!mention")
	if asked.Path != "./go.mod" || asked.Tool != "" || asked.Mentions ||
		!asked.span.Subs || asked.span.Who[0].Name != "ada" {
		t.Errorf("asked %+v", asked)
	}
	want(t, ask(t, k, `{"file":"go.mod","tool":" Bash "}`), findMost,
		"9 Bash calls on go.mod")
	if asked.Tool != "Bash" {
		t.Errorf("asked for %q", asked.Tool)
	}
}

// TestFileMentions checks that calls that only mention a file are counted
// apart, and listed and marked when all is asked.
//
//	tests: question.mentioning, question.called, question.calls
//	behaviour: mentions are one count, with how to see them
//	ft:id=karl.tool.file_mentions
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestFile
//	added: 2026-12-23
func TestFileMentions(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := calling()
	got := both(s)
	got.Mentions, got.Calls[1].Mention = 3, true
	asked := m.naming(got, 0)
	want(t, ask(t, k, `{"file":"go.mod"}`), findMost,
		"9 calls on go.mod", "\n3 more only mention it: add \"all\":true\n")
	want(t, ask(t, k, `{"file":"go.mod","all":true}`), findMost,
		"9 calls naming go.mod", "\n3 of them only mention it\n",
		"«1 a/go.mod» (mentions it)\n", "«cat go.mod»\n")
	if !asked.Mentions {
		t.Errorf("asked %+v", asked)
	}
	m, k = mocked(t)
	m.naming(recall.Naming{Mentions: 1}, 0)
	want(t, ask(t, k, `{"file":"go.mod"}`), helpMost,
		"no call on go.mod\n1 more only mentions it: add \"all\":true")
}

// TestFileShort checks that a list that may not be all of them says why,
// and how to ask for what could not be placed.
//
//	tests: question.short, perhaps, question.unreadable
//	behaviour: says what keeps the list from being complete
//	anti-test of: TestFile
//	ft:id=karl.tool.file_short
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestFileShort(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	got := both(calling())
	got.Unsure = []store.Count{{Value: "../x/go.mod", N: 3},
		{Value: "go.mod", N: 2}, {Value: "y/go.mod", N: 1}}
	got.Undated, got.Damaged, got.Behind = 1, 4, true
	m.naming(got, 7)
	want(t, ask(t, k, `{"file":"/a/go.mod"}`), findMost,
		`may be it too, directory unknown: {"file":"x/go.mod"} 3 `+
			`{"file":"go.mod"} 2`+"\n",
		"1 undated call left out by from/to",
		"4 damaged events were not read",
		"karl is behind: the newest calls may be missing",
		"!y/go.mod", "!unreadable")
	want(t, ask(t, k, `{"file":"/a/go.mod","all":true}`), findMost,
		"7 unreadable parts elsewhere #aaaabbbbcccc")
}

// TestFileNone checks an answer of no calls: short, and with what else is
// known as far as it fits.
//
//	tests: question.unnamed, question.calls
//	behaviour: says there is none, and how to ask for what may be
//	anti-test of: TestFile
//	ft:id=karl.tool.file_none
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestFileNone(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	m.naming(recall.Naming{}, 0)
	if got := ask(t, k, `{"file":"go.sum"}`); got != "no call on go.sum" {
		t.Errorf("%q", got)
	}
	m, k = mocked(t)
	m.naming(recall.Naming{Behind: true, Undated: 3,
		Unsure: []store.Count{{Value: "go.sum", N: 2}},
		Tools:  []store.Count{{Value: "Read", N: 6}}}, 5)
	want(t, ask(t, k, `{"file":"/a/go.sum","tool":"Edit","who":["ada"]}`),
		helpMost, "no Edit call on /a/go.sum; skipped 5 unreadable\n",
		`may be it too, directory unknown: {"file":"go.sum"} 2`,
		"karl is behind", "3 undated left out", "by tool: Read 6")
	want(t, ask(t, k, `{"file":"/a/go.sum","tool":"Edit"}`), helpMost,
		"no Edit call on /a/go.sum\n", "!unreadable")
}

// TestFileFails checks that recall failing is a failure, not an answer of
// none.
//
//	tests: question.file
//	behaviour: a failing recall fails the answer
//	anti-test of: TestFile
//	ft:id=karl.tool.file_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestFileFails(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	any := gomock.Any()
	m.recall.EXPECT().Naming(any, any, any, any).
		Return(recall.Naming{}, errDown)
	want(t, ask(t, k, `{"file":"go.sum"}`), helpMost, "karl failed: made up")
}
