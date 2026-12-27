// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/journal"
	"github.com/the-vorrh/karl/serve"
)

// written are the lines of the journal in a rig's folder.
func written(r *rig) []journal.Entry {
	r.t.Helper()
	got, err := journal.Read(r.dir, time.Time{}, 100,
		func(journal.Entry) bool { return true })
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// journaled is a rig that keeps a journal.
func journaled(t *testing.T) *rig {
	return newRig(t, func(c *serve.Config) {
		c.Journal = slog.New(journal.Open(c.Dir, time.Now).Handler())
	})
}

// TestAQuestionIsWrittenDown asks as a session of a harness, at home in a
// folder whose name is not plain.
//
//	tests: Server.jot, Client.From
//	behaviour: writes who asked, what they asked, and the answer whole
//	ft:id=karl.serve.journal.asked
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestARefusalIsWrittenDown
//	added: 2026-12-24
func TestAQuestionIsWrittenDown(t *testing.T) {
	t.Parallel()
	r := journaled(t)
	const answer = "one line\nand another, of «ünïcode»"
	r.says(answer)
	r.start()
	r.rest()
	from := r.client.As("Made Up").From("abc-123", "/homes/a da\n")
	request := `{"from":"2001-02-03"}`
	if _, err := from.Ask(t.Context(), []byte(request)); err != nil {
		t.Fatal(err)
	}
	r.ask(`{"find":"x"}`)
	got := written(r)
	if len(got) != 2 || !got[0].Question() || got[0].Answer != answer ||
		string(got[0].Request) != request || got[0].Harness != "made-up" ||
		got[0].Session != "abc-123" || got[0].Home != "/homes/a da\n" {
		t.Fatalf("wrote %+v", got)
	}
	if got[1].Session != "" || got[1].Harness != "unknown" {
		t.Errorf("one who does not say is %+v", got[1])
	}
}

// TestARefusalIsWrittenDown asks with the database down, and with what is
// not a question.
//
//	tests: Server.jot, Server.ask
//	behaviour: writes a refusal with its reason, and no answer
//	anti-test of: TestAQuestionIsWrittenDown
//	ft:id=karl.serve.journal.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-24
func TestARefusalIsWrittenDown(t *testing.T) {
	t.Parallel()
	r := journaled(t)
	r.start()
	r.rest()
	r.ask("not json")
	r.down = errMade
	r.ask(`{"find":"x"}`)
	got := written(r)
	if len(got) != 2 || !strings.Contains(got[0].Reason, "not JSON") ||
		got[0].Request != nil || got[0].Answer != "" ||
		!strings.Contains(got[1].Reason, "database is not answering") ||
		string(got[1].Request) != `{"find":"x"}` {
		t.Errorf("wrote %+v", got)
	}
}
