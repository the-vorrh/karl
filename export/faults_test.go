// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package export_test

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/export"
	"github.com/the-vorrh/karl/store"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// TestWhatIsCountedIsCountedExactly writes a subagent's session with names,
// effort, tokens and results that answer no call, in uneven numbers.
//
//	tests: Write, Counts.String
//	behaviour: counts each thing left out or changed, and nothing else
//	ft:id=karl.export.write.counts
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestWhatHasNoPlaceIsCounted
//	added: 2026-12-23
func TestWhatIsCountedIsCountedExactly(t *testing.T) {
	t.Parallel()
	name := func(kind vulturev1.NameKind) *vulturev1.Event {
		b := vulturev1.Name_builder{Kind: &kind}
		return vulturev1.Event_builder{Name: b.Build()}.Build()
	}
	worked := turnBy(vulturev1.Role_ROLE_ASSISTANT,
		vulturev1.TurnKind_TURN_KIND_PLAIN, "done")
	worked.GetTurn().SetEffort("high")
	worked.GetTurn().SetOutputTokens(3)
	// The first result has no call above it, and the next to last no id.
	events := []store.Stored{event(1, gave("", `"a"`)),
		event(2, calls("c1", "Read", "{}")), event(3, gave("c1", `"b"`)),
		event(4, calls("c2", "Read", "{}")), event(5, gave("", `"c"`)),
		event(6, name(vulturev1.NameKind_NAME_KIND_AGENT)),
		event(7, name(vulturev1.NameKind_NAME_KIND_UNSPECIFIED)),
		event(8, name(vulturev1.NameKind_NAME_KIND_UNSPECIFIED)),
		event(9, worked), event(10, typed("good")),
		event(11, typed("more"))}
	events[0].Held[0].Session.About.SetParentSession("id-up")
	for i := range events[1:] {
		events[i+1].Held = events[0].Held
	}
	got, counts := written(t, holding(t, events...))
	want := []string{`tool {"content_type":"text","parts":["a"]}`,
		`assistant to Read {"content_type":"code","language":"json",` +
			`"text":"{}"}`,
		`toolRead {"content_type":"text","parts":["b"]}`,
		`assistant to Read {"content_type":"code","language":"json",` +
			`"text":"{}"}`, "empty",
		`tool {"content_type":"text","parts":["c"]}`,
		`assistant {"content_type":"text","parts":["done"]}`,
		`user {"content_type":"text","parts":["good"]}`,
		`user {"content_type":"text","parts":["more"]}`}
	if have := said(t, got); !slices.Equal(have, want) {
		t.Errorf("got %q", have)
	}
	left := map[string]int{"a subagent's parent": 1, "agent names": 1,
		"titles other than the present one": 2, "effort settings": 1,
		"per-turn token counts": 1, "tool call ids": 2,
		"the session's platform, folder and project": 1}
	changed := map[string]int{"results no longer tied to a call": 2,
		"results of no known call, under no tool's name": 2}
	if fmt.Sprint(counts.Left) != fmt.Sprint(left) ||
		fmt.Sprint(counts.Changed) != fmt.Sprint(changed) {
		t.Errorf("%+v", counts)
	}
	// A call that opens the session, and a result that is not its.
	first, _ := written(t, holding(t, event(1, calls("c", "T", "{}")),
		event(2, gave("other", `"x"`))))
	if have := said(t, first); len(have) != 3 || have[1] != "empty" {
		t.Errorf("got %q", have)
	}
	one := export.Counts{Left: map[string]int{"one thing": 1}}
	if one.String() != "0 conversations, 0 messages, of 0 events\n"+
		"no place in the format:\n  one thing: 1\n" {
		t.Errorf("said %q", one.String())
	}
}

// TestAThoughtOrAFileWithNoWords writes turns that lack one thing or more.
//
//	tests: writing.turn
//	behaviour: a turn of thinking alone is one message under the turn's id,
//	and one with no words has an empty list of them
//	ft:id=karl.export.write.wordless
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestASessionBecomesAConversation
//	added: 2026-12-23
func TestAThoughtOrAFileWithNoWords(t *testing.T) {
	t.Parallel()
	turn := func(thinking bool, file string) *vulturev1.Event {
		of := turnBy(vulturev1.Role_ROLE_ASSISTANT,
			vulturev1.TurnKind_TURN_KIND_PLAIN)
		if thinking {
			of.GetTurn().SetThinking([]string{"hm"})
		}
		if file != "" {
			a := &vulturev1.Attachment{}
			a.SetName(file)
			of.GetTurn().SetAttachments([]*vulturev1.Attachment{a})
		}
		return of
	}
	got, _ := written(t, holding(t, event(1, turn(true, "")),
		event(2, turn(true, "f")), event(3, turn(false, "g"))))
	thought := `assistant {"content_type":"thoughts","thoughts":` +
		`[{"summary":"","content":"hm"}]}`
	empty := `assistant {"content_type":"text","parts":[]}`
	want := []string{thought, thought, empty, empty}
	if have := said(t, got); !slices.Equal(have, want) {
		t.Fatalf("got %q", have)
	}
	if got.line(t)[0].ID != export.MessageID(event(1, nil).Ref) {
		t.Error("the thought is under", got.line(t)[0].ID)
	}
}

// TestTimesAndIDsAreAsTheFormatHasThem writes an untimed event after timed
// ones, a time of few microseconds, a result of blank words and blocks that
// only look like words, and one event twice.
//
//	tests: Write
//	behaviour: writes times to the microsecond, ids as uuids, each node
//	once, and content it cannot take apart as it is
//	ft:id=karl.export.write.shapes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestResultsAsTheyWere
//	added: 2026-12-23
func TestTimesAndIDsAreAsTheFormatHasThem(t *testing.T) {
	t.Parallel()
	untimed := event(1, typed("when?"))
	untimed.Time = time.Time{}
	timed := event(2, gave("", `"\n"`))
	timed.Time = time.Unix(1_000_000_123, 7000)
	blank := event(3, gave("", "\n"))
	odd := event(4, gave("", `[{"type":"other","text":"t"},`+
		`{"type":"text"}]`))
	got, counts := written(t, holding(t, timed, blank, odd, untimed))
	line := got.line(t)
	if string(got.Created) != "981173109.000007" ||
		string(line[0].Created) != "1000000123.000007" {
		t.Error("times", string(got.Created), string(line[0].Created))
	}
	root := got.Current
	for got.Mapping[root].Parent != nil {
		root = *got.Mapping[root].Parent
	}
	if len(root) != 36 || strings.Count(root, "-") != 4 {
		t.Error("the root is", root)
	}
	if have := said(t, got)[1:3]; !slices.Equal(have, []string{
		`tool {"content_type":"text","parts":["\n"]}`,
		`tool {"content_type":"text","parts":["{\"type\":\"other\",` +
			`\"text\":\"t\"}","{\"type\":\"text\"}"]}`,
	}) || counts.Changed["result blocks that are not words, "+
		"written as JSON"] != 2 {
		t.Errorf("got %q, %+v", have, counts)
	}
	// Sorted by id, these two are the last nodes of all, and a node
	// written twice could not be read.
	last := event(0, typed("twice"))
	last.Ref = strings.Repeat("f", 32)
	written(t, holding(t, last, last))
}

// TestAMessageCostsLittle writes many small messages and weighs what that
// took from the heap. It is not parallel, so that only it is weighed.
//
//	tests: writing.room
//	behaviour: small pieces of text share one buffer
//	ft:id=karl.export.arena.shared
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestASessionBecomesAConversation
//	added: 2026-12-23
func TestAMessageCostsLittle(t *testing.T) {
	events := make([]store.Stored, 200)
	for i := range events {
		events[i] = event(i, typed("short"))
	}
	s := holding(t, events...)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	written(t, s)
	runtime.ReadMemStats(&after)
	// A buffer to a piece would be 40 MB.
	if took := after.TotalAlloc - before.TotalAlloc; took > 8<<20 {
		t.Error("took", took, "bytes")
	}
}
