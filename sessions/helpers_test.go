// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/generate"
	"github.com/the-vorrh/vulture/generate/generatev1"
	"google.golang.org/protobuf/encoding/prototext"
)

// TestMain runs the tests beside a Postgres of their own.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.sessions.helpers.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestMain(m *testing.M) {
	var stop func()
	go func() {
		stop = pgtest.Start()
		close(serving)
	}()
	code := m.Run()
	<-serving
	stop()
	os.Exit(code)
}

// serving is closed once Postgres has started, which goes on beside the
// tests that have no use for it.
var serving = make(chan struct{})

// seed is the text seed of transcripts written by these tests.
const seed = 11

// transcript is a made-up transcript and the harness form it is in.
type transcript struct {
	name   string
	codex  bool
	legacy bool
}

// forms are each harness form a transcript can be generated in.
var forms = []transcript{{}, {codex: true}, {codex: true, legacy: true}}

// render writes the transcript's bytes for a session id.
func (from transcript) render(t *testing.T, id string,
	words generate.Words) []byte {
	t.Helper()
	var body []byte
	var err error
	if from.codex {
		body, err = generate.Rollout(from.name, id, words,
			generate.Form{Legacy: from.legacy})
	} else {
		body, err = generate.Scenario(from.name, words)
	}
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// place is where a harness would keep a session's file, under a root.
func (from transcript) place(root, id string) string {
	if from.codex {
		return filepath.Join(root, "sessions", "2026", "10", "01",
			"rollout-2026-10-01T09-00-00-"+id+".jsonl")
	}
	return filepath.Join(root, "-made-up", id+".jsonl")
}

// open puts bytes where the harness would and lists the one session.
func (from transcript) open(t *testing.T, id string,
	body []byte) listed {
	t.Helper()
	return from.under(t, t.TempDir(), id, body)
}

// under is open in a root given, where a session can be written again
// for less than a new directory costs.
func (from transcript) under(t *testing.T, root, id string,
	body []byte) listed {
	t.Helper()
	write(t, from.place(root, id), body)
	open := vulture.Open
	if from.codex {
		open = vulture.OpenCodex
	}
	library, err := open(root)
	if err != nil {
		t.Fatal(err)
	}
	return find(t, library, id)
}

// write puts a file, making its directory.
func write(t *testing.T, path string, body []byte) {
	t.Helper()
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = os.WriteFile(path, body, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// listed is one session and the library that lists it.
type listed struct {
	library *vulture.Library
	session *vulturev1.Session
}

// find returns the session with an id.
func find(t *testing.T, library *vulture.Library, id string) listed {
	t.Helper()
	session, err := library.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return listed{library: library, session: session}
}

// source is the session as sessions gives it.
func (of listed) source() stream.Source {
	return Source(of.library, of.session, nil)
}

// items reads the whole session and fails on any error.
func (of listed) items(t *testing.T) []stream.Item {
	t.Helper()
	var made []stream.Item
	for each, err := range of.source().Items {
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, each)
	}
	return made
}

// events reads what vulture itself yields for the session.
func (of listed) events(t *testing.T) []*vulturev1.Event {
	t.Helper()
	var made []*vulturev1.Event
	for each, err := range of.library.Events(of.session) {
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, each)
	}
	return made
}

// claudeSession reads bytes as a Claude Code session.
func claudeSession(t *testing.T, body []byte) listed {
	t.Helper()
	return transcript{}.open(t, generate.SessionID(seed), body)
}

// keys returns the keys of items, in order.
func keys(items []stream.Item) []string {
	var made []string
	for _, each := range items {
		made = append(made, each.Key)
	}
	return made
}

// turns returns the items that are turns.
func turns(items []stream.Item) []stream.Item {
	var made []stream.Item
	for _, each := range items {
		if each.Event.HasTurn() {
			made = append(made, each)
		}
	}
	return made
}

// everything is a scenario with every kind of event in it, among them a
// summary that never comes, followed by a damaged line and a later turn.
const everything = `name: "everything"
steps { typed: true }
steps { named: true }
steps { reply { thinking: true } }
steps { reply { tools: "Read" outcome: OUTCOME_PICTURED } }
steps { compaction {} }
steps { damage: DAMAGE_UNREADABLE }
steps { typed: true }
steps { named: true }
steps { refusal { marked: true } }
steps { compaction { summary: true } }
steps { copies: 2 }
steps { damage: DAMAGE_UNKNOWN_TYPE }
steps { compaction {} }
`

// built renders the scenario of everything for a harness.
func built(t *testing.T, from transcript, id string) []byte {
	t.Helper()
	told := new(generatev1.Scenario)
	err := prototext.Unmarshal([]byte(everything), told)
	var body []byte
	if err == nil && from.codex {
		told.SetSteps(withoutCopies(told.GetSteps()))
		body, err = generate.RenderRollout(told, id,
			generate.Plain(seed), generate.Form{Legacy: from.legacy})
	} else if err == nil {
		body, err = generate.Render(told, generate.Plain(seed))
	}
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// withoutCopies drops the step a rollout has no way to write.
func withoutCopies(steps []*generatev1.Step) []*generatev1.Step {
	var made []*generatev1.Step
	for _, each := range steps {
		if !each.HasCopies() {
			made = append(made, each)
		}
	}
	return made
}

// typedAt is when the queued messages of these tests were typed: before
// anything in the generated transcript they are put into.
var typedAt = time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)

// queueLine is a queue-operation line written when the messages of these
// tests were typed.
func queueLine(t *testing.T, operation, content, reason string) []byte {
	t.Helper()
	return queueLineAt(t, typedAt, operation, content, reason)
}

// queueLineAt generates one queue-operation line from vulture's recorded
// shape of the operation, then says when and what it is about.
func queueLineAt(t *testing.T, when time.Time,
	operation, content, reason string) []byte {
	t.Helper()
	record := generated(t, operation)
	record["timestamp"] = when.Format(time.RFC3339Nano)
	if content != "" {
		record["content"] = content
	}
	if reason != "" {
		record["reason"] = reason
	}
	line, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return append(line, '\n')
}

// generated fills vulture's shape of a queue operation with made-up values.
func generated(t *testing.T, operation string) map[string]any {
	t.Helper()
	shapes, err := generate.Shapes()
	if err != nil {
		t.Fatal(err)
	}
	for _, each := range shapes {
		mark := []byte(`"operation":"` + operation + `"`)
		if !bytes.Contains(each.Template(), mark) {
			continue
		}
		filled, err := generate.NewFiller(generate.Plain(seed)).
			Fill(each.Template())
		var record map[string]any
		if err == nil {
			err = json.Unmarshal(filled, &record)
		}
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	t.Fatalf("no shape for %s", operation)
	return nil
}

// join puts lines together.
func join(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// aside is the words of a message delivered mid-turn.
const aside = "made-up words typed while it worked"

// prose is a generated typed turn and reply, and the words typed.
func prose(t *testing.T) ([]byte, string) {
	t.Helper()
	from := transcript{name: "prose"}
	body := from.render(t, "", generate.Plain(seed))
	first := turns(claudeSession(t, body).items(t))[0]
	return body, first.Event.GetTurn().GetTexts()[0]
}

// queuedTranscript has a message sent after a turn and one delivered in the
// middle of one.
func queuedTranscript(t *testing.T) []byte {
	t.Helper()
	body, said := prose(t)
	return join(queueLine(t, enqueue, said, ""),
		queueLine(t, "dequeue", "", ""), body,
		queueLine(t, enqueue, aside, ""),
		queueLine(t, remove, aside, absorbed))
}

// bodies returns every transcript of a form: the built-in scenarios, the
// scenario of everything and, for Claude Code, one with queued messages.
func bodies(t *testing.T, form transcript, id string) map[string][]byte {
	t.Helper()
	made := map[string][]byte{"everything": built(t, form, id)}
	for _, name := range generate.Names() {
		form.name = name
		made[name] = form.render(t, id, generate.Plain(seed))
	}
	if !form.codex {
		made["queued"] = queuedTranscript(t)
	}
	return made
}

// citeOf is where an event is.
func citeOf(of *vulturev1.Event) *vulturev1.Cite { return vulture.Cite(of) }

// slicesEqual reports whether two lists of lines are the same.
func slicesEqual(a, b []int64) bool { return slices.Equal(a, b) }
