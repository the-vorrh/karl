// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/sessions"
)

// longTurns are numbered typed turns of two kilobytes each.
func longTurns(from, to int) string {
	var made strings.Builder
	for n := from; n < to; n++ {
		fmt.Fprintf(&made, `{"type":"user","uuid":"made-up-%d",`+
			`"version":"1.0","timestamp":"2026-10-01T09:00:00Z",`+
			`"message":{"role":"user","content":"%d %s"}}`+"\n", n, n,
			strings.Repeat("word ", 400))
	}
	return made.String()
}

// answering is a line that looks an earlier one up.
const answering = `{"type":"user","uuid":"made-up-result",` +
	`"timestamp":"2026-10-01T09:01:00Z","message":{"role":"user",` +
	`"content":[{"type":"tool_result","tool_use_id":"made-up-call",` +
	`"content":"ok"}]}}` + "\n"

// TestKarlReadsALargeTranscriptOn loads one that is large, adds a line to
// it, and finds only that line new. A week on, it keeps nothing for it.
//
//	tests: Server, Client.Update
//	behaviour: reads a large transcript on, and drops its state once finished
//	ft:id=karl.serve.readon.reads_a_large_transcript_on
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestUpdateWithNothingNew
//	added: 2026-12-23
func TestKarlReadsALargeTranscriptOn(t *testing.T) {
	t.Parallel()
	config := real(t)
	root := t.TempDir()
	path := filepath.Join(root, "-made-up", "made-up-long.jsonl")
	body := longTurns(0, 2200)
	write(t, path, []byte(body))
	config.Homes = []serve.Home{{Harness: "claude", Path: root}}
	s, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	finishedThen(t, s, config.Dir, func() {
		write(t, path, []byte(body+answering))
		came, err := serve.NewClient(config.Dir).Update(t.Context())
		if err != nil || came.Sessions != 1 || came.Events != 1 {
			t.Errorf("came %+v: %v", came, err)
		}
	})
	if got := reaches(t, config.Database); got != 1 {
		t.Errorf("%d copies keep state while still written to", got)
	}
	passAt(t, config, time.Now().Add(sessions.ReadOnWithin+time.Hour))
	if got := reaches(t, config.Database); got != 0 {
		t.Errorf("%d copies keep state once long finished", got)
	}
}

// passAt runs a new karl through one pass with its clock at a time.
func passAt(t *testing.T, config serve.Config, at time.Time) {
	t.Helper()
	s, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	passed := make(chan struct{})
	var once sync.Once
	serve.SetClock(s, func() time.Time { return at },
		func(ctx context.Context, _ time.Duration) {
			once.Do(func() { close(passed) })
			<-ctx.Done()
		}, time.After)
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-passed
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// reaches counts the copies the database keeps state for.
func reaches(t *testing.T, url string) (n int) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	// Closing fails only for a connection that is lost already.
	defer func() { _ = conn.Close(t.Context()) }()
	const count = `SELECT count(*) FROM reaches`
	if err := conn.QueryRow(t.Context(), count).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
