// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	"github.com/the-vorrh/vulture/generate"
)

// exchanges writes numbered turns of a long session: words, a call and its
// result, about three and a half kilobytes each.
func exchanges(from, to int) string {
	var out strings.Builder
	for n := from; n < to; n++ {
		id := fmt.Sprintf("made-up-%d", n)
		out.WriteString(spokenLine(id+"-said", n%60,
			strings.Repeat("word ", 600)))
		out.WriteString(made("assistant", id+"-reply", n%60,
			replied(strings.Replace(called, "made-up-call", id, 1))))
		out.WriteString(made("user", id+"-result", n%60,
			`"message":{"role":"user","content":[{"type":"tool_result",`+
				`"tool_use_id":"`+id+`","content":"ok"}]}`))
	}
	return out.String()
}

// growing is a session in one place that is added to and collected.
type growing struct {
	root string
	into *store.Store
	// resumed says the last read went on from an earlier one.
	resumed bool
}

// collect writes the transcript and collects it as serve would.
func (of *growing) collect(t *testing.T, body string) collect.Report {
	t.Helper()
	id := generate.SessionID(seed)
	write(t, transcript{}.place(of.root, id), []byte(body))
	library, err := vulture.Open(of.root)
	if err != nil {
		t.Fatal(err)
	}
	source := find(t, library, id).source()
	read := source.ReadOn
	if read == nil {
		t.Fatalf("%d bytes and not read on", len(body))
	}
	source.ReadOn = func(ctx context.Context, state []byte,
		index stream.Index) (stream.Reading, error) {
		reading, err := read(ctx, state, index)
		of.resumed = !reading.Again
		return reading, err
	}
	report, err := collect.Run(t.Context(), of.into,
		each([]stream.Source{source}))
	if err != nil || report.Failed != 0 {
		t.Fatalf("%+v: %v", report.Failures, err)
	}
	return report
}

// TestALargeSessionIsReadOnThroughTheStore collects a transcript, adds to
// it and collects again: only what is new is added, and the store holds
// what reading the whole would give.
//
//	tests: Source, collect.Run, store.PutReached
//	behaviour: stores from a growing transcript just what reading whole gives
//	ft:id=karl.sessions.readon.a_large_session_through_the_store
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestAChangedTranscriptIsReadAgain
//	added: 2026-12-23
func TestALargeSessionIsReadOnThroughTheStore(t *testing.T) {
	t.Parallel()
	<-serving
	into, err := store.Open(t.Context(), pgtest.Fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(into.Close)
	of := &growing{root: t.TempDir(), into: into}
	body := exchanges(0, 1200)
	first := of.collect(t, body)
	if of.resumed || first.Added == 0 {
		t.Fatalf("first read resumed %v, added %d", of.resumed,
			first.Added)
	}
	body += exchanges(1200, 1202)
	second := of.collect(t, body)
	if !of.resumed || second.Added == 0 || second.Added > 20 {
		t.Fatalf("then resumed %v, added %d of %d", of.resumed,
			second.Added, first.Added)
	}
	holdsWhole(t, into, []byte(body), first.Added+second.Added)
}

// holdsWhole checks the store against a whole read of the transcript.
func holdsWhole(t *testing.T, into *store.Store, body []byte, count int) {
	t.Helper()
	whole := claudeSession(t, body)
	stored := everyStored(t, into)
	var items, amiss int
	for item, err := range whole.source().Items {
		if err != nil {
			t.Fatal(err)
		}
		items++
		got := stored[refOf(item.Key)]
		if !held(got, item, whole.source().Session.Key) {
			amiss++
		}
	}
	if amiss != 0 || len(stored) != items || count != items {
		t.Errorf("%d of %d items amiss; %d stored, %d counted", amiss,
			items, len(stored), count)
	}
}
