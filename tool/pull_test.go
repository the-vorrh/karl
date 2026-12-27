// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/store"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
	"pgregory.net/rapid"
)

// hostile are pieces of text that could upset a reader or a mark.
var hostile = []string{
	"word", " ", "\n", "\n\n", "\r\n", "\t", "| ", "|", "«", "»",
	"#4fec9c05b7f6 2031-01-01 00:00 ada «", "more: {\"pull\":\"#1\"}",
	"\x1b[31m", "\x1b]0;", "\x07", "\x00", "\u0085", "\u2028", "\u202e",
	"\u200d", "é", "東京", "🙂", "\xff", "\xc3",
}

// drawText draws hostile words, sometimes very long.
func drawText(t *rapid.T, label string) string {
	piece := rapid.SampledFrom(hostile)
	parts := rapid.SliceOfN(piece, 0, 30).Draw(t, label)
	times := rapid.SampledFrom([]int{1, 1, 40, 500}).Draw(t, label+" x")
	return strings.Repeat(strings.Join(parts, ""), times)
}

// nextOf reads the request for the next part, if the answer gives one.
func nextOf(t rapid.TB, answer string) (Request, bool) {
	last := answer[strings.LastIndex(answer, "\n")+1:]
	_, ask, found := strings.Cut(last, ": ")
	var req Request
	if !found || !strings.HasPrefix(ask, `{"pull":`) ||
		strings.HasPrefix(last, "| ") {
		return req, false
	}
	if err := json.Unmarshal([]byte(ask), &req); err != nil {
		t.Fatalf("%q: %v", last, err)
	}
	return req, true
}

// pulled follows every part of a pull and gives the parts, none of which
// may be longer than a part is allowed.
func pulled(t rapid.TB, k Karl, req Request) []string {
	var parts []string
	for {
		got := Answer(context.Background(), k, req)
		if len(got) > pullMost {
			t.Fatalf("%d bytes: %q", len(got), got[:300])
		}
		parts = append(parts, got)
		next, more := nextOf(t, got)
		if !more {
			return parts
		}
		if next.Pull == req.Pull || len(parts) > 400 {
			t.Fatalf("no progress at %+v", next)
		}
		req = next
	}
}

// quotedIn joins the recalled lines of some parts, with no line breaks.
func quotedIn(parts []string) string {
	var out strings.Builder
	for _, part := range parts {
		for line := range strings.SplitSeq(part, "\n") {
			if words, ok := strings.CutPrefix(line, "| "); ok {
				out.WriteString(words)
			}
		}
	}
	return out.String()
}

// wholeOf is what the recalled lines of events should join to.
func wholeOf(events []store.Stored, all bool) string {
	var out strings.Builder
	for _, s := range events {
		out.WriteString(strings.ReplaceAll(body(s.Event, all), "\n", ""))
	}
	return out.String()
}

// TestPullWhole checks that the parts of any run of events make it whole:
// one event, its neighbours or its session.
//
//	tests: question.pull, pulling.page, pulling.write, take
//	behaviour: the parts of a pull hold every byte of every event once
//	ft:id=karl.tool.pull_whole
//	ft:role=property
//	ft:inputs=seeded-rng
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPullAlone
//	added: 2026-12-22
func TestPullWhole(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		m, k := mocked(rt)
		s := &shelf{}
		for range rapid.IntRange(1, 6).Draw(rt, "events") {
			s.put("ada", "a1", said(drawText(rt, "text")))
		}
		s.put("bo", "b1", said("another session's"))
		m.over(s)
		mine := s.events[:len(s.events)-1]
		at := rapid.IntRange(0, len(mine)-1).Draw(rt, "at")
		req := Request{Pull: short(mine[at]),
			All: rapid.Bool().Draw(rt, "all")}
		want := wholeOf(mine[at:at+1], req.All)
		switch rapid.SampledFrom([]string{"one", "around",
			"session"}).Draw(rt, "how") {
		case "around":
			req.Around, want = 9, wholeOf(mine, req.All)
		case "session":
			req.Pull, want = "claude:a1", wholeOf(mine, req.All)
		}
		if got := quotedIn(pulled(rt, k, req)); got != want {
			rt.Fatalf("%+v: %d bytes, want %d", req, len(got),
				len(want))
		}
	})
}

// TestLongSession checks a session longer than one read of the store.
//
//	tests: pulling.event, question.after, position
//	behaviour: walks a long session once, in order, across reads
//	ft:id=karl.tool.long_session
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPullRefused
//	added: 2026-12-22
func TestLongSession(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	var want []string
	for i := range 3*sessionPage + 7 {
		s.put("ada", "a1", said(fmt.Sprintf("turn %d.", i)))
		want = append(want, fmt.Sprintf("turn %d.", i))
		s.put("bo", "b1", said("elsewhere"))
	}
	m.over(s)
	got := quotedIn(pulled(t, k, Request{Pull: "claude:a1"}))
	if !strings.HasPrefix(got, "turn 0.") ||
		strings.Contains(got, "elsewhere") ||
		strings.Count(got, "turn ") != len(want) {
		t.Errorf("%d turns", strings.Count(got, "turn "))
	}
}

// TestPullPair checks that a call comes with its result, and a result with
// its call.
//
//	tests: pulling.widen, withPartner, paired
//	behaviour: pulls a call and its result together, from either one
//	ft:id=karl.tool.pull_pair
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestPullPair(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	asked := s.put("ada", "a1", call("Bash", `{"command":"ls"}`, "c1"))
	s.put("ada", "a1", said("between"))
	gave := s.put("ada", "a1", result("main.go", "c1"))
	m.over(s)
	for _, e := range []store.Stored{asked, gave} {
		want(t, ask(t, k, `{"pull":"`+short(e)+`"}`), pullMost,
			"ada call Bash · claude:a1\n| {\"command\":\"ls\"}",
			"ada result · claude:a1\n| main.go", "!between")
	}
}

// TestPullAlone checks that a call with no result near is given alone.
//
//	tests: withPartner
//	behaviour: gives a call with no result by itself
//	anti-test of: TestPullPair
//	ft:id=karl.tool.pull_alone
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestPullAlone(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	asked := s.put("ada", "a1", call("Bash", `{"command":"ls"}`, "c1"))
	s.put("ada", "a1", result("other", "c2"))
	m.over(s)
	got := ask(t, k, `{"pull":"`+short(asked)+`"}`)
	want(t, got, pullMost, "call Bash", "!other")
}

// TestAroundMarks checks that the event asked for is marked among its
// neighbours.
//
//	tests: pulling.write
//	behaviour: marks the event asked for among those around it
//	ft:id=karl.tool.around_marks
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPullAlone
//	added: 2026-12-22
func TestAroundMarks(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	for _, text := range []string{"one", "two", "three"} {
		s.put("ada", "a1", said(text))
	}
	m.over(s)
	got := ask(t, k, `{"pull":"`+short(s.events[1])+`","around":1}`)
	want(t, got, pullMost, "> "+short(s.events[1]), "\n| one\n",
		"\n| three")
	if strings.Count(got, "> #") != 1 {
		t.Errorf("marked %q", got)
	}
}

// TestPullCite checks that a transcript's cite pulls its line, and that a
// session id that looks like one still pulls the session.
//
//	tests: pulling.gather
//	behaviour: takes a transcript's cite, and falls back to a session
//	ft:id=karl.tool.pull_cite
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPullRefused
//	added: 2026-12-22
func TestPullCite(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	s.put("ada", "a1", said("the first line"))
	m.over(s)
	want(t, ask(t, k, `{"pull":"1f0c2e9a:1"}`), pullMost, "the first line")
	want(t, ask(t, k, `{"pull":"1f0c2e9a:9"}`), helpMost, "nothing at")
}

// TestPullRefused checks the pulls that cannot be given.
//
//	tests: question.lookUp
//	behaviour: refuses an unknown or ambiguous cite, saying what to pull
//	ft:id=karl.tool.pull_refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestPullRefused(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	a := s.put("ada", "a1", said("x"))
	s.events = append(s.events, a)
	s.events[1].Ref = a.Ref[:citeHex] + "ffff"
	m.over(s)
	want(t, ask(t, k, `{"pull":"`+short(a)+`"}`), helpMost,
		"more than one event", a.Ref, s.events[1].Ref)
	want(t, ask(t, k, `{"pull":"#`+a.Ref+`"}`), pullMost, "| x")
	want(t, ask(t, k, `{"pull":"#0123"}`), helpMost, "read anew")
	want(t, ask(t, k, `{"pull":"nobody"}`), helpMost, "nothing at")
}

// sentinels sets every string in a message, and those inside it, to a
// word of its own, and lists the words.
func sentinels(m protoreflect.Message, in string, words *[]string) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		word := fmt.Sprintf("zz%d-%s-%s", len(*words), in, f.Name())
		switch {
		case f.ContainingOneof() != nil && !f.HasOptionalKeyword():
		case f.Kind() == protoreflect.StringKind && f.IsList():
			m.Mutable(f).List().Append(protoreflect.ValueOfString(word))
			*words = append(*words, word)
		case f.Kind() == protoreflect.StringKind:
			m.Set(f, protoreflect.ValueOfString(word))
			*words = append(*words, word)
		case f.Kind() == protoreflect.MessageKind && f.IsList():
			sentinels(m.Mutable(f).List().AppendMutable().Message(),
				string(f.Name()), words)
		case f.Kind() == protoreflect.MessageKind && !f.IsMap() &&
			f.Message().FullName() != "google.protobuf.Timestamp":
			sentinels(m.Mutable(f).Message(), string(f.Name()), words)
		}
	}
}

// filled is an event of each sort, its strings all set, with the words
// put in them.
func filled() (events []*vulturev1.Event, words [][]string) {
	sorts := (&vulturev1.Event{}).ProtoReflect().Descriptor().
		Oneofs().ByName("of").Fields()
	for i := range sorts.Len() {
		event := &vulturev1.Event{}
		var set []string
		inside := event.ProtoReflect().Mutable(sorts.Get(i)).Message()
		sentinels(inside, "", &set)
		events, words = append(events, event), append(words, set)
	}
	return events, words
}

// unsaid pulls an event and lists the words it did not give.
func unsaid(
	t *testing.T, event *vulturev1.Event, words []string, all bool,
) []string {
	m, k := mocked(t)
	s := &shelf{}
	e := s.put("ada", "a1", event)
	m.over(s)
	got := strings.Join(pulled(t, k, Request{Pull: short(e), All: all}),
		"\n")
	return slices.DeleteFunc(slices.Clone(words), func(w string) bool {
		return strings.Contains(got, w)
	})
}

// TestNothingHidden fills every string of every sort of event: a pull of
// everything must give each.
//
//	tests: parts, fields, rest, without, sortOf, question.header
//	behaviour: every string an event holds comes through a pull with all
//	ft:id=karl.tool.nothing_hidden
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-22
func TestNothingHidden(t *testing.T) {
	t.Parallel()
	events, words := filled()
	for i, event := range events {
		if lost := unsaid(t, event, words[i], true); len(lost) > 0 {
			t.Errorf("lost %v", lost)
		}
	}
}

// TestBookkeeping checks that a plain pull leaves out only an event's own
// cite.
//
//	tests: fields
//	behaviour: a plain pull leaves out an event's own cite and nothing else
//	anti-test of: TestNothingHidden
//	ft:id=karl.tool.bookkeeping
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestBookkeeping(t *testing.T) {
	t.Parallel()
	events, words := filled()
	for i, event := range events {
		lost := unsaid(t, event, words[i], false)
		own := func(w string) bool { return strings.Contains(w, "-cite-") }
		if len(lost) == 0 || slices.ContainsFunc(lost,
			func(w string) bool { return !own(w) }) {
			t.Errorf("left out %v", lost)
		}
	}
}

// TestWholeInNext checks that an event too big for what is left of a part
// starts the next one, unsplit.
//
//	tests: pulling.write
//	behaviour: an event that fits a part whole is never split across two
//	ft:id=karl.tool.whole_in_next
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPullWhole
//	added: 2026-12-22
func TestWholeInNext(t *testing.T) {
	t.Parallel()
	m, k := mocked(t)
	s := &shelf{}
	long := strings.Repeat("forty bytes of text on one line, again.\n", 60)
	s.put("ada", "a1", said("first "+long))
	s.put("ada", "a1", said("second "+long))
	m.over(s)
	parts := pulled(t, k, Request{Pull: "claude:a1"})
	if len(parts) != 2 || strings.Contains(parts[0], "second") ||
		!strings.HasPrefix(parts[1], short(s.events[1])) {
		t.Errorf("%d parts: %q", len(parts), parts)
	}
}
