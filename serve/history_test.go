// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve

import (
	"slices"
	"testing"
)

// TestOnlyHistoryIsHistory gives a config with a folder of karl's that holds
// more than its index, and a codex home that holds more than sessions.
//
//	tests: history
//	behaviour: names where history is kept, and never a folder that holds
//	other things too, the reading of which would be hidden
//	ft:id=karl.serve.history.only
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestOnlyHistoryIsHistory(t *testing.T) {
	t.Parallel()
	got := history(Config{Dir: "/d/karl", Homes: []Home{
		{Harness: "codex", Path: "/h/.codex"}, {Harness: "gemini", Path: "/h"},
		{Harness: "claude", Path: "/h/.claude/projects"}}})
	want := []string{"/d/karl/index", "/h/.codex/sessions",
		"/h/.codex/archived_sessions", "/h/.codex/history.jsonl",
		"/h/.gemini/tmp", "/h/.claude/projects"}
	if !slices.Equal(got, want) {
		t.Errorf("history is in %q, want %q", got, want)
	}
}
