// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package export_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/export"
	"github.com/the-vorrh/karl/export/exportmock"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
	"google.golang.org/protobuf/types/known/durationpb"
)

// base is a made up time.
var base = time.Date(2001, 2, 3, 4, 5, 6, 7000, time.UTC)

// event is a made event at a place among a session's.
func event(n int, of *vulturev1.Event) store.Stored {
	about := &vulturev1.Session{}
	about.SetId("id-a")
	return store.Stored{Ref: fmt.Sprintf("%032x", n), Event: of,
		Time: base.Add(time.Duration(n) * time.Second),
		Held: []store.Held{{Title: "made title", Session: stream.Session{
			Key: "claude:a", Platform: "claude", About: about}}}}
}

// turnBy is a turn of a role and kind.
func turnBy(
	role vulturev1.Role, kind vulturev1.TurnKind, texts ...string,
) *vulturev1.Event {
	b := vulturev1.Turn_builder{Role: &role, Kind: &kind, Texts: texts}
	return vulturev1.Event_builder{Turn: b.Build()}.Build()
}

// typed is what a person typed.
func typed(text string) *vulturev1.Event {
	return turnBy(vulturev1.Role_ROLE_USER,
		vulturev1.TurnKind_TURN_KIND_TYPED, text)
}

// calls is a call of a tool.
func calls(id, tool, input string) *vulturev1.Event {
	b := vulturev1.Call_builder{Id: &id, Tool: &tool, Input: &input}
	return vulturev1.Event_builder{Call: b.Build()}.Build()
}

// gave is a result of a call.
func gave(call, content string) *vulturev1.Event {
	b := vulturev1.Result_builder{CallId: &call, Content: &content}
	return vulturev1.Event_builder{Result: b.Build()}.Build()
}

// holding is a mock store of one session with these events.
func holding(t *testing.T, events ...store.Stored) *exportmock.MockStore {
	s := exportmock.NewMockStore(gomock.NewController(t))
	some := gomock.Any()
	s.EXPECT().Standing(some).AnyTimes().Return(
		[]store.Standing{{ID: 1, Key: "claude:a", Native: "id-a"}}, nil)
	s.EXPECT().Span(some, some, some).AnyTimes().Return(events, nil)
	return s
}

// message is a message as a reader takes it apart.
type message struct {
	ID     string `json:"id"`
	Author struct {
		Role string `json:"role"`
		Name string `json:"name"`
	} `json:"author"`
	Created   jsontext.Value `json:"create_time"`
	Content   jsontext.Value `json:"content"`
	Recipient string         `json:"recipient"`
	Metadata  jsontext.Value `json:"metadata"`
}

// chat is a conversation as a reader takes it apart.
type chat struct {
	ID      string         `json:"id"`
	Title   string         `json:"title"`
	Created jsontext.Value `json:"create_time"`
	Updated jsontext.Value `json:"update_time"`
	Current string         `json:"current_node"`
	Mapping map[string]struct {
		Parent   *string  `json:"parent"`
		Children []string `json:"children"`
		Message  *message `json:"message"`
	} `json:"mapping"`
}

// line are the messages from the root down, a nil for an empty node.
func (c chat) line(t *testing.T) []*message {
	t.Helper()
	var all []*message
	seen := 1
	if below := c.Mapping[c.Current].Children; len(below) != 0 {
		t.Fatalf("the current node has children: %q", below)
	}
	for id := c.Current; c.Mapping[id].Parent != nil; {
		all = append(all, c.Mapping[id].Message)
		above := *c.Mapping[id].Parent
		if !slices.Equal(c.Mapping[above].Children, []string{id}) {
			t.Fatalf("%s is no only child of %s", id, above)
		}
		id, seen = above, seen+1
	}
	if seen != len(c.Mapping) {
		t.Fatalf("%d nodes on a line of %d", seen, len(c.Mapping))
	}
	slices.Reverse(all)
	return all
}

// written exports the one session and reads it back.
func written(t *testing.T, s export.Store) (chat, export.Counts) {
	t.Helper()
	var out strings.Builder
	counts, err := export.Write(t.Context(), &out, s, export.Pick{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var all []chat
	if err := json.Unmarshal([]byte(out.String()), &all); err != nil ||
		len(all) != 1 {
		t.Fatalf("%d conversations, %v: %s", len(all), err, out.String())
	}
	return all[0], counts
}

// spell is a message as a short line.
func spell(m *message) string {
	if m == nil {
		return "empty"
	}
	to := ""
	if m.Recipient != "all" {
		to = " to " + m.Recipient
	}
	return fmt.Sprintf("%s%s%s %s", m.Author.Role, m.Author.Name, to,
		m.Content)
}

// said are a conversation's messages, spelled.
func said(t *testing.T, c chat) []string {
	var all []string
	for _, m := range c.line(t) {
		all = append(all, spell(m))
	}
	return all
}

// TestASessionBecomesAConversation writes a question and an answer that
// was thought about.
//
//	tests: Write
//	behaviour: writes a session as a line of messages under a root
//	ft:id=karl.export.write.conversation
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAStoreThatFailsIsReported
//	added: 2026-12-23
func TestASessionBecomesAConversation(t *testing.T) {
	t.Parallel()
	answer := turnBy(vulturev1.Role_ROLE_ASSISTANT,
		vulturev1.TurnKind_TURN_KIND_PLAIN, "yes", "and no")
	answer.GetTurn().SetThinking([]string{"weigh it"})
	answer.GetTurn().SetModel("made-model")
	s := holding(t, event(1, typed("shall I?")), event(2, answer))
	got, counts := written(t, s)
	want := []string{`user {"content_type":"text","parts":["shall I?"]}`,
		`assistant {"content_type":"thoughts","thoughts":` +
			`[{"summary":"","content":"weigh it"}]}`,
		`assistant {"content_type":"text","parts":["yes","and no"]}`}
	if !slices.Equal(said(t, got), want) || got.ID != "id-a" ||
		got.Title != "made title" {
		t.Fatalf("%q %q: %q", got.ID, got.Title, said(t, got))
	}
	line := got.line(t)
	if line[0].ID != export.MessageID(event(1, nil).Ref) ||
		line[1].ID != export.ThinkingID(event(2, nil).Ref) ||
		line[2].ID != export.MessageID(event(2, nil).Ref) ||
		!strings.Contains(string(line[2].Metadata), "made-model") ||
		string(got.Created) != "981173107.000007" ||
		string(got.Updated) != "981173108.000007" ||
		counts.Messages != 3 || counts.Events != 2 {
		t.Errorf("%s %s %+v %s", got.Created, line[0].ID, counts,
			line[2].Metadata)
	}
}

// TestCallsAreTiedToResults writes calls made together and alone, and
// results that cannot be tied.
//
//	tests: Write
//	behaviour: puts each result under its call, or under no call at all
//	ft:id=karl.export.write.pairs
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestCallsAreTiedToResults(t *testing.T) {
	t.Parallel()
	s := holding(t,
		event(1, calls("c1", "Read", `{"p":1}`)),
		event(2, calls("c2", "Bash", "ls")),
		event(3, gave("c1", `"one"`)), event(10, typed("wait")),
		event(4, gave("c2", `"two"`)),
		event(5, gave("c2", `"more"`)),
		event(6, turnBy(vulturev1.Role_ROLE_ASSISTANT,
			vulturev1.TurnKind_TURN_KIND_PLAIN, "seen")),
		event(7, gave("c1", `"late"`)),
		event(8, calls("c3", "Read", "{}")), event(9, gave("gone", `"x"`)))
	got, counts := written(t, s)
	text := func(words string) string {
		return `{"content_type":"text","parts":["` + words + `"]}`
	}
	code := func(input string) string {
		return `{"content_type":"code","language":"json","text":` + input +
			`}`
	}
	want := []string{
		"assistant to Read " + code(`"{\"p\":1}"`), "toolRead " + text("one"),
		"assistant to Bash " + code(`"ls"`), "toolBash " + text("two"),
		"toolBash " + text("more"), "user " + text("wait"),
		"assistant " + text("seen"),
		"toolRead " + text("late"), "assistant to Read " + code(`"{}"`),
		"empty", "tool " + text("x")}
	if !slices.Equal(said(t, got), want) {
		t.Fatalf("got %q", said(t, got))
	}
	changes := map[string]int{
		"results moved up to follow their calls":            3,
		"results moved above what was said as the tool ran": 2,
		"results no longer tied to a call":                  3,
		"results of no known call, under no tool's name":    1}
	if fmt.Sprint(counts.Changed) != fmt.Sprint(changes) ||
		counts.Messages != 10 || counts.Left["tool call ids"] != 3 {
		t.Errorf("%+v", counts)
	}
}

// odd are events of each kind the format has no place for.
func odd() []store.Stored {
	zero := int64(0)
	var all []*vulturev1.Event
	for _, b := range []vulturev1.Event_builder{
		{Boundary: &vulturev1.Boundary{}}, {Finding: &vulturev1.Finding{}},
		{Record: &vulturev1.Record{}}, {Refusal: &vulturev1.Refusal{}},
		{Usage: &vulturev1.Usage{}},
	} {
		all = append(all, b.Build())
	}
	for _, kind := range []vulturev1.NameKind{
		vulturev1.NameKind_NAME_KIND_AGENT,
		vulturev1.NameKind_NAME_KIND_AI_TITLE} {
		b := vulturev1.Name_builder{Kind: &kind}
		all = append(all, vulturev1.Event_builder{Name: b.Build()}.Build())
	}
	meta := turnBy(vulturev1.Role_ROLE_UNSPECIFIED,
		vulturev1.TurnKind_TURN_KIND_HARNESS, "put in")
	meta.GetTurn().SetEffort("high")
	meta.GetTurn().SetInputTokens(3)
	done := gave("c", "")
	done.GetResult().SetExitCode(zero)
	done.GetResult().SetDuration(durationpb.New(time.Second))
	done.GetResult().SetStatus(
		vulturev1.ResultStatus_RESULT_STATUS_CANCELLED)
	side := turnBy(vulturev1.Role_ROLE_ASSISTANT,
		vulturev1.TurnKind_TURN_KIND_SIDECHAIN, "below")
	all = append(all, meta, done, side)
	var held []store.Stored
	for i, e := range all {
		held = append(held, event(i+1, e))
	}
	return held
}

// TestWhatHasNoPlaceIsCounted writes each thing the format cannot hold.
//
//	tests: Write, Counts.String
//	behaviour: counts by name everything left out or written otherwise
//	ft:id=karl.export.write.counted
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestASessionBecomesAConversation
//	added: 2026-12-23
func TestWhatHasNoPlaceIsCounted(t *testing.T) {
	t.Parallel()
	events := odd()
	events[7].Medium = "irc"
	got, counts := written(t, holding(t, events...))
	text := counts.String()
	for _, want := range []string{"compaction boundaries: 1", "findings: 1",
		"records of directory, branch, version or withdrawal: 1",
		"refusals: 1", "token counts: 1", "agent names: 1",
		"titles other than the present one: 1", "exit codes: 1",
		"tool durations: 1", "effort settings: 1",
		"per-turn token counts: 1", "media other than the harness: 1",
		"the session's platform, folder and project: 1",
		"turns with no role written as the user's: 1",
		"turn kinds written as hidden messages: 1",
		"cancelled results written as plain ones: 1",
		"shown turns whose kind the format does not keep: 1",
		"1 conversations, 3 messages, of 3 events"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q in:\n%s", want, text)
		}
	}
	line := got.line(t)
	meta, side := string(line[0].Metadata), string(line[2].Metadata)
	if !strings.Contains(meta, "visually_hidden") ||
		strings.Contains(side, "visually_hidden") {
		t.Errorf("metadata %s and %s", meta, side)
	}
}

// several is a mock store of these sessions, by key.
func several(
	t *testing.T, of map[string][]store.Stored,
) *exportmock.MockStore {
	s := exportmock.NewMockStore(gomock.NewController(t))
	var all []store.Standing
	for i, key := range slices.Sorted(maps.Keys(of)) {
		all = append(all, store.Standing{ID: int64(i), Key: key})
	}
	some := gomock.Any()
	s.EXPECT().Standing(some).AnyTimes().Return(all, nil)
	s.EXPECT().Identify(some, some).AnyTimes().DoAndReturn(
		func(_ context.Context, key string) ([]store.Identity, error) {
			return []store.Identity{{Key: key}}, nil
		})
	s.EXPECT().Span(some, some, some).AnyTimes().DoAndReturn(
		func(_ context.Context, span stream.Span, _ int,
		) ([]store.Stored, error) {
			return of[span.Who[0].Session], nil
		})
	return s
}

// inside is the text of an export, without its brackets.
func inside(t *testing.T, s export.Store, only ...string) string {
	t.Helper()
	var out strings.Builder
	pick := export.Pick{Sessions: only}
	if _, err := export.Write(t.Context(), &out, s, pick, nil); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(strings.TrimPrefix(out.String(), "["), "]\n")
}

// TestNothingPassesBetweenSessions writes long and short sessions one
// after another, and each alone.
//
//	tests: Write
//	behaviour: writes a session the same whatever was written before it
//	ft:id=karl.export.write.apart
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestNothingPassesBetweenSessions(t *testing.T) {
	t.Parallel()
	// Enough messages and text to need more than one piece of room, and
	// one result longer than a piece.
	quoted := func(word string, n int) string {
		return `"` + strings.Repeat(word+`\n`, n) + `"`
	}
	var long []store.Stored
	for i := range 300 {
		long = append(long, event(i, gave("c", quoted("first", 50))))
	}
	long = append(long, event(300, gave("c", quoted("wide", 20_000))))
	of := map[string][]store.Stored{
		"claude:a": long,
		"claude:b": {event(1, calls("c", "Read", "{}")),
			event(2, gave("c", quoted("second", 3)))},
		"claude:c": long[:100],
	}
	s := several(t, of)
	var alone []string
	for _, key := range slices.Sorted(maps.Keys(of)) {
		alone = append(alone, inside(t, s, key))
	}
	if got := inside(t, s); got != strings.Join(alone, ",\n") {
		t.Errorf("together is not each alone: %d bytes", len(got))
	}
}
