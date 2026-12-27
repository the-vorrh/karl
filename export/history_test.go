// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package export_test

import (
	"encoding/json/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/export"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/store"
)

// TestMain runs the tests beside a throwaway Postgres.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.export.history.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestMain(m *testing.M) {
	stop := pgtest.Start()
	code := m.Run()
	stop()
	os.Exit(code)
}

// collected is a store holding a small made history.
func collected(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), pgtest.Fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	made := generate.New(generate.Plan{Seed: 3,
		To: time.Date(2001, 6, 1, 0, 0, 0, 0, time.UTC)})
	report, err := collect.Run(t.Context(), s, made.Sources())
	if err != nil || len(report.Failures) > 0 {
		t.Fatal(err, report.Failures)
	}
	return s
}

// exported writes every session of a store, subagents too.
func exported(t *testing.T, s export.Store) ([]chat, export.Counts) {
	t.Helper()
	var out strings.Builder
	counts, err := export.Write(t.Context(), &out, s,
		export.Pick{Subs: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var all []chat
	if err := json.Unmarshal([]byte(out.String()), &all); err != nil {
		t.Fatal(err)
	}
	return all, counts
}

// tied checks each tool's message: it is below the call it answers, or
// below what is no call. It returns how many are below their calls.
func tied(t *testing.T, c chat) int {
	t.Helper()
	n, line := 0, c.line(t)
	for i, m := range line {
		if m == nil || m.Author.Role != "tool" || i == 0 ||
			line[i-1] == nil || line[i-1].Recipient == "all" ||
			line[i-1].Author.Role != "assistant" {
			continue
		}
		if line[i-1].Recipient != m.Author.Name {
			t.Errorf("%s: a %q result under a %q call", c.ID,
				m.Author.Name, line[i-1].Recipient)
		}
		n++
	}
	return n
}

// TestAGeneratedHistoryIsWritten exports a made history from a real store
// and reads it as the format is read.
//
//	tests: Write
//	behaviour: writes every session of a made history, results under calls
//	ft:id=karl.export.history.generated
//	ft:role=correctness
//	ft:inputs=seeded-rng:3
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestAGeneratedHistoryIsWritten(t *testing.T) {
	t.Parallel()
	s := collected(t)
	all, counts := exported(t, s)
	messages, results := 0, 0
	for _, c := range all {
		for _, m := range c.line(t) {
			if m != nil {
				messages++
			}
		}
		results += tied(t, c)
	}
	standing, err := s.Standing(t.Context())
	if err != nil || len(all) != len(standing) ||
		counts.Conversations != len(all) || counts.Messages != messages ||
		results == 0 {
		t.Errorf("%d of %d sessions, %d messages, %d tied: %s", len(all),
			len(standing), messages, results, counts)
	}
	again, _ := exported(t, s)
	for i, c := range again {
		if c.ID != all[i].ID || c.Current != all[i].Current {
			t.Errorf("a second export differs at %s", c.ID)
		}
	}
}
