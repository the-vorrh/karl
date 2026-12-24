// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/janearc/karl/stream"
	"github.com/janearc/karl/stream/streammock"
	"github.com/janearc/vulture/generate"
	"go.uber.org/mock/gomock"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

//go:generate go tool mockgen -package streammock -destination ../stream/streammock/index.go github.com/janearc/karl/stream Index

// pool are the scenarios whose lines the made sessions are cut from.
var pool = []string{"compaction", "copies", "copies-twice", "damaged",
	"early-copy", "foreign-preserved", "names", "no-summary", "origins",
	"refusals", "summary-like", "tools", "trailing-compaction",
	"unreadable-first"}

// memory is a generated mock index that holds what it is given.
func memory(t *testing.T) stream.Index {
	t.Helper()
	held := map[int64]map[stream.Line]bool{}
	made := streammock.NewMockIndex(gomock.NewController(t))
	made.EXPECT().Add(gomock.Any(), gomock.Any()).AnyTimes().DoAndReturn(
		func(_ context.Context, lines []stream.Line) error {
			for _, each := range lines {
				if held[each.Ref] == nil {
					held[each.Ref] = map[stream.Line]bool{}
				}
				held[each.Ref][each] = true
			}
			return nil
		})
	made.EXPECT().Find(gomock.Any(), gomock.Any()).AnyTimes().DoAndReturn(
		func(_ context.Context, refs []int64) ([]stream.Line, error) {
			var found []stream.Line
			for _, ref := range refs {
				for each := range held[ref] {
					found = append(found, each)
				}
			}
			return found, nil
		})
	return made
}

// reader reads one growing session a part at a time.
type reader struct {
	from  transcript
	index stream.Index
	state []byte
	// root is where the session is written, made at the first read.
	root string
	// again counts the reads that started at the beginning.
	again int
	// account adds up what the reads since the last such one took in.
	account stream.Account
}

// read reads on over the file as it now is.
func (of *reader) read(t *testing.T, body []byte) []stream.Item {
	t.Helper()
	now := of.lists(t, body)
	asked := reading{library: now.library, session: now.session,
		platform: string(now.library.Harness(now.session))}
	read, err := asked.readOn(t.Context(), of.state, of.index)
	if err != nil {
		t.Fatal(err)
	}
	if read.Again {
		of.again++
		of.account = stream.Account{}
	}
	var made []stream.Item
	for item, err := range read.Items {
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, item)
	}
	state, lines := read.Reached()
	if err := of.index.Add(t.Context(), lines); err != nil {
		t.Fatal(err)
	}
	of.account.Add(read.Account())
	of.state = state
	return made
}

// lists writes the session in the reader's place and lists it.
func (of *reader) lists(t *testing.T, body []byte) listed {
	t.Helper()
	if of.root == "" {
		of.root = t.TempDir()
	}
	return of.from.under(t, of.root, generate.SessionID(seed), body)
}

// once keeps the first item of each key, which is what a store holds.
func once(items []stream.Item) []stream.Item {
	seen := map[string]bool{}
	var made []stream.Item
	for _, each := range items {
		if !seen[each.Key] {
			seen[each.Key], made = true, append(made, each)
		}
	}
	return made
}

// differ reports how two readings of one session differ, or nothing.
func differ(whole, parts []stream.Item) string {
	for i, each := range whole {
		if i >= len(parts) {
			return fmt.Sprintf("%d items of %d", len(parts), len(whole))
		}
		got := parts[i]
		if got.Key != each.Key || got.Position != each.Position ||
			!got.Time.Equal(each.Time) ||
			!proto.Equal(got.Event, each.Event) {
			return fmt.Sprintf("item %d: %d %v, want %d %v", i,
				got.Position, got.Event, each.Position, each.Event)
		}
	}
	if len(parts) != len(whole) {
		return fmt.Sprintf("%d items of %d", len(parts), len(whole))
	}
	return ""
}

// inParts reads a transcript cut at each place and then whole, and says
// how the two differ, and how many reads started at the beginning.
func inParts(t *testing.T, from transcript, body []byte,
	cuts []int) (string, int) {
	t.Helper()
	of := &reader{from: from, index: memory(t)}
	parts := of.cut(t, body, cuts)
	whole, account := of.lists(t, body).accounted(t)
	diff := differ(once(whole), once(parts))
	if diff == "" {
		diff = unlike(account, of.account)
	}
	return diff, of.again
}

// cut reads a transcript as it grows to each place and then whole, the
// state and index made anew.
func (of *reader) cut(t *testing.T, body []byte,
	cuts []int) []stream.Item {
	t.Helper()
	of.index, of.state, of.again = memory(t), nil, 0
	var parts []stream.Item
	for _, at := range append(cuts, len(body)) {
		parts = append(parts, of.read(t, body[:at])...)
	}
	return parts
}

// splitAtEachLine reads a transcript in two parts, cut after each line in
// turn, against one reading of the whole.
func splitAtEachLine(t *testing.T, from transcript, body []byte) {
	t.Helper()
	of := &reader{from: from}
	whole := once(of.lists(t, body).items(t))
	ends := lineEnds(body)
	for _, at := range ends[:len(ends)-1] {
		parts := once(of.cut(t, body, []int{at}))
		if got := differ(whole, parts); got != "" || of.again != 1 {
			t.Fatalf("legacy %v cut at %d, %d whole: %s", from.legacy, at,
				of.again, got)
		}
	}
}

// accounted reads the whole session, and gives its account.
func (of listed) accounted(t *testing.T) ([]stream.Item,
	stream.Account) {
	t.Helper()
	source := of.source()
	var made []stream.Item
	for item, err := range source.Items {
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, item)
	}
	return made, source.Account()
}

// unlike reports how the account of parts differs from that of the whole.
func unlike(whole, parts stream.Account) string {
	if whole.Units != parts.Units || !maps.Equal(whole.Of, parts.Of) ||
		!maps.Equal(whole.Loss, parts.Loss) ||
		!maps.Equal(whole.Types, parts.Types) {
		return fmt.Sprintf("accounts: %+v, in parts %+v", whole, parts)
	}
	return ""
}

// lineEnds are the places just after each newline.
func lineEnds(body []byte) []int {
	var made []int
	for i, b := range body {
		if b == '\n' {
			made = append(made, i+1)
		}
	}
	return made
}

// TestEveryScenarioSplitAtEachLine reads each scenario in two parts, cut
// after every line, and finds what reading it whole gives.
//
//	tests: Source
//	behaviour: reading on after any line gives what reading whole gives
//	anti-test of: TestAChangedTranscriptIsReadAgain
//	ft:id=karl.sessions.readon.every_scenario_split_at_each_line
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestEveryScenarioSplitAtEachLine(t *testing.T) {
	t.Parallel()
	for _, name := range pool {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			splitAtEachLine(t, transcript{}, transcript{name: name}.render(t,
				generate.SessionID(seed), generate.Plain(seed)))
		})
	}
}

// stock is what soups are made from, generated once: each scenario under
// a few seeds, and a message entering and leaving the queue.
type stock struct {
	bodies            [][][]byte
	enqueued, removed []byte
}

// stocked generates the stock.
func stocked(t *testing.T) stock {
	t.Helper()
	made := stock{enqueued: queueLine(t, enqueue, aside, ""),
		removed: queueLineAt(t, typedAt.Add(time.Minute), remove, aside,
			absorbed)}
	for _, name := range pool {
		for from := range uint64(2) {
			body := transcript{name: name}.render(t,
				generate.SessionID(seed), generate.Plain(from))
			lines := bytes.SplitAfter(body, []byte("\n"))
			made.bodies = append(made.bodies, slices.DeleteFunc(lines,
				func(line []byte) bool { return len(line) == 0 }))
		}
	}
	return made
}

// soup makes a transcript of lines from several scenarios, some moved
// later, some repeated, with queued messages among them.
//
// A moved result answers a call far back, and a repeated line is a copy
// where vulture takes it for one.
func (of stock) soup(random *rand.Rand) []byte {
	var lines [][]byte
	for range 1 + random.IntN(3) {
		lines = append(lines, of.bodies[random.IntN(len(of.bodies))]...)
	}
	for range random.IntN(6) {
		from := 1 + random.IntN(len(lines)-1)
		moved := lines[from]
		if random.IntN(2) == 0 {
			lines = slices.Delete(lines, from, from+1)
		}
		lines = slices.Insert(lines, from+random.IntN(len(lines)-from+1),
			moved)
	}
	return bytes.Join(of.queuedAmong(random, lines), nil)
}

// queuedAmong puts a message into the queue, and later takes it out.
func (of stock) queuedAmong(random *rand.Rand,
	lines [][]byte) [][]byte {
	for range random.IntN(3) {
		at := 1 + random.IntN(len(lines))
		lines = slices.Insert(lines, at, of.enqueued)
		later := at + 1 + random.IntN(len(lines)-at)
		lines = slices.Insert(lines, later, of.removed)
	}
	return lines
}

// cutsOf are places to cut a transcript: at line ends and within lines.
func cutsOf(random *rand.Rand, body []byte) []int {
	ends := lineEnds(body)
	var made []int
	for range 1 + random.IntN(5) {
		cut := ends[random.IntN(len(ends))]
		if random.IntN(3) == 0 {
			cut = 1 + random.IntN(len(body))
		}
		made = append(made, cut)
	}
	slices.Sort(made)
	// A first part with no whole line has no state to go on from.
	return slices.DeleteFunc(made, func(cut int) bool {
		return cut < ends[0]
	})
}

// TestReadInPartsIsReadWhole cuts mixed-up sessions into parts anywhere,
// torn lines included, and finds the same keys, positions and events.
//
//	tests: Source
//	behaviour: reading on in any parts gives what reading whole gives
//	anti-test of: TestAChangedTranscriptIsReadAgain
//	ft:id=karl.sessions.readon.read_in_parts_is_read_whole
//	ft:role=correctness
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestReadInPartsIsReadWhole(t *testing.T) {
	t.Parallel()
	from := stocked(t)
	for n := range uint64(100) {
		random := rand.New(rand.NewPCG(n, 29))
		body := from.soup(random)
		cuts := cutsOf(random, body)
		if got, again := inParts(t, transcript{}, body, cuts); got != "" || again > 1 {
			t.Fatalf("seed %d, cuts %v, %d whole: %s", n, cuts, again,
				got)
		}
	}
}

// called is the content of a reply that calls one made-up tool.
const called = `[{"type":"tool_use","id":"made-up-call",` +
	`"name":"Bash","input":{}}]`

// made is one hand-written line of a transcript.
func made(kind, uuid string, minute int, rest string) string {
	return fmt.Sprintf(`{"type":%q,"uuid":%q,`+
		`"timestamp":"2026-10-01T09:%02d:00Z",%s}`+"\n",
		kind, uuid, minute, rest)
}

// replied is the rest of a reply with the content given.
func replied(content string) string {
	return `"message":{"role":"assistant","content":` + content + `}`
}

// colliding makes a transcript in which a later call reads to vulture as a
// copy of another turn, having its role, size of content and time.
//
// The copy is therefore no call, and a result answers the first one. The
// copy names a version or not, so that karl remembers it or looks it up.
func colliding(versioned bool) string {
	copied := replied(called)
	if versioned {
		copied = `"version":"1.0",` + copied
	}
	words := `"` + strings.Repeat("a", len(called)-2) + `"`
	return made("assistant", "made-up-first", 1, replied(called)) +
		made("assistant", "made-up-words", 2, replied(words)) +
		made("system", "made-up-fold", 3,
			`"subtype":"compact_boundary"`) +
		made("assistant", "made-up-copy", 2, copied) +
		made("user", "made-up-result", 4, `"message":{"role":"user",`+
			`"content":[{"type":"tool_result",`+
			`"tool_use_id":"made-up-call","content":"ok"}]}`)
}

// TestACopyStaysACopyWhenReadAgain hands vulture the line a chosen line
// is a copy of, so that it is not taken for the original.
//
//	tests: Source
//	behaviour: keeps a line a copy when it is handed to vulture again
//	ft:id=karl.sessions.readon.a_copy_stays_a_copy_when_read_again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestEveryScenarioSplitAtEachLine
//	added: 2026-12-23
func TestACopyStaysACopyWhenReadAgain(t *testing.T) {
	t.Parallel()
	for _, versioned := range []bool{false, true} {
		body := []byte(colliding(versioned))
		ends := lineEnds(body)
		got, _ := inParts(t, transcript{}, body, []int{ends[len(ends)-2]})
		if got != "" {
			t.Errorf("versioned %v: %s", versioned, got)
		}
	}
}

// spokenLine is a typed turn with the words given.
func spokenLine(uuid string, minute int, words string) string {
	return made("user", uuid, minute, fmt.Sprintf(
		`"version":"1.0","message":{"role":"user","content":%q}`, words))
}

// rewrites are the ways a transcript can stop being what was read, each
// taking the part read and giving what is there next.
//
// The long line last keeps the others out of the stretch that is hashed.
var rewrites = map[string]func(read string) string{
	"cut short": func(read string) string {
		return read[:strings.LastIndex(read[:len(read)-1], "\n")+1]
	},
	"end rewritten": func(read string) string {
		return strings.Replace(read, "zzz\"", "zzy\"", 1)
	},
	"first line rewritten": func(read string) string {
		return strings.Replace(read, "made-up opening",
			"made-up opened!", 1)
	},
	"looked-up line rewritten": func(read string) string {
		return strings.Replace(read, "made-up-call", "made-up-cull", 1)
	},
	"looked-up line run into the next": func(read string) string {
		return strings.Replace(read, "{}}]}}\n", "{}}]}} ", 1)
	},
	"looked-up line garbled": func(read string) string {
		return strings.Replace(read, `{"type":"assistant"`,
			`["type":"assistant"`, 1)
	},
}

// TestAChangedTranscriptIsReadAgain starts at the beginning when the part
// read is not as it was, and gives what reading it whole gives.
//
//	tests: Source
//	behaviour: reads from the start a transcript that was not only added to
//	anti-test of: TestReadInPartsIsReadWhole
//	ft:id=karl.sessions.readon.a_changed_transcript_is_read_again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAChangedTranscriptIsReadAgain(t *testing.T) {
	t.Parallel()
	read := spokenLine("made-up-open", 0, "made-up opening") +
		made("assistant", "made-up-first", 1, replied(called)) +
		spokenLine("made-up-long", 2, strings.Repeat("z", 2*tailSize))
	result := made("user", "made-up-result", 4, `"message":{"role":`+
		`"user","content":[{"type":"tool_result",`+
		`"tool_use_id":"made-up-call","content":"ok"}]}`)
	for name, change := range rewrites {
		of := &reader{index: memory(t)}
		of.read(t, []byte(read))
		now := []byte(change(read) + result)
		got := of.read(t, now)
		whole := claudeSession(t, now).items(t)
		if diff := differ(once(whole), once(got)); of.again != 2 ||
			diff != "" {
			t.Errorf("%s: %d from the start: %s", name, of.again, diff)
		}
	}
}

// TestAStateThatCannotBeUsedIsNotReadOnFrom starts at the beginning for a
// state of another revision, or one that is no state.
//
//	tests: Source
//	behaviour: reads from the start given a state it cannot use
//	ft:id=karl.sessions.readon.a_state_that_cannot_be_used
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReadInPartsIsReadWhole
//	added: 2026-12-23
func TestAStateThatCannotBeUsedIsNotReadOnFrom(t *testing.T) {
	t.Parallel()
	body := []byte(spokenLine("made-up-open", 0, "made-up opening"))
	of := &reader{index: memory(t)}
	of.read(t, body)
	other := bytes.Replace(of.state, []byte(readOnRevision),
		[]byte("0.0 v0.0.0"), 1)
	for _, state := range [][]byte{other, []byte("made-up")} {
		of.state = state
		if got := of.read(t, body); len(got) == 0 {
			t.Errorf("nothing read from %q", state)
		}
	}
	if of.again != 3 {
		t.Errorf("%d of 3 reads started at the beginning", of.again)
	}
}

// TestTheVultureReadOnWithIsTheOneBuilt fails when go.mod names another
// vulture, so that claudeMarks is looked over again before it is used.
//
//	tests: Source
//	behaviour: the saved state is tied to the vulture that is built in
//	ft:id=karl.sessions.readon.the_vulture_read_on_with_is_built
//	ft:role=build
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=a fact about go.mod, with no second case
//	added: 2026-12-23
func TestTheVultureReadOnWithIsTheOneBuilt(t *testing.T) {
	t.Parallel()
	mod, err := os.ReadFile("../go.mod")
	want := "github.com/janearc/vulture " + vultureRead + "\n"
	if err != nil || !bytes.Contains(mod, []byte(want)) {
		t.Fatalf("go.mod does not require vulture %s: %v\n"+
			"see claudeMarks, then change vultureRead", vultureRead, err)
	}
}

// grown is a listed transcript of a harness's form, its size said.
func grown(t *testing.T, from transcript, size int) stream.Source {
	t.Helper()
	body := from.render(t, generate.SessionID(seed), generate.Plain(seed))
	now := from.open(t, generate.SessionID(seed), body)
	now.session.SetBytes(int64(size))
	return now.source()
}

// TestOnlyALargeTranscriptIsReadOn gives a way to read on for one that is
// large, so that small finished sessions keep no index.
//
//	tests: Source
//	behaviour: offers to read on only in a large transcript that can grow
//	ft:id=karl.sessions.readon.only_a_large_transcript_is_read_on
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=the small and other-harness cases are beside it
//	added: 2026-12-23
func TestOnlyALargeTranscriptIsReadOn(t *testing.T) {
	t.Parallel()
	for _, from := range []transcript{{name: "plain"},
		{name: "plain", codex: true}} {
		if grown(t, from, readOnFrom).ReadOn == nil {
			t.Errorf("codex %v: large and read whole", from.codex)
		}
		if grown(t, from, readOnFrom-1).ReadOn != nil {
			t.Errorf("codex %v: small and read on", from.codex)
		}
	}
	packed := claudeSession(t, []byte(spokenLine("made-up", 0, "made-up")))
	packed.session.SetBytes(readOnFrom)
	packed.session.SetPath(packed.session.GetPath() + ".zst")
	if packed.source().ReadOn != nil {
		t.Error("a compressed transcript is read on")
	}
}

// TestATranscriptNotWrittenToLatelyIsNotReadOn keeps no state for one
// taken for finished, a moment past the edge of what is lately.
//
//	tests: Source
//	behaviour: reads on only a transcript written to within seven days
//	ft:id=karl.sessions.readon.one_not_written_to_lately_is_not_read_on
//	ft:role=correctness
//	ft:inputs=seeded-rng:11
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=the other side of the edge is beside it
//	added: 2026-12-23
func TestATranscriptNotWrittenToLatelyIsNotReadOn(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)
	of := claudeSession(t, []byte(spokenLine("made-up", 0, "made-up")))
	of.session.SetBytes(readOnFrom)
	for age, on := range map[time.Duration]bool{0: true,
		ReadOnWithin: true, ReadOnWithin + time.Microsecond: false} {
		of.session.SetModified(timestamppb.New(now.Add(-age)))
		source := sourceAt(of.library, of.session, nil, now)
		if got := source.ReadOn != nil; got != on {
			t.Errorf("written %v ago: read on %v, want %v", age, got, on)
		}
	}
}
