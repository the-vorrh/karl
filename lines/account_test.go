// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package lines_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/the-vorrh/karl/lines"
	"github.com/the-vorrh/karl/stream"
)

// TestAFolderOfEventsIsAccountedFor counts every line of a conversation's
// file, the blank ones and the session's among them.
//
//	tests: ReadAll, Source.Account
//	behaviour: accounts for every line of a file of events
//	ft:id=karl.lines.account.a_folder_is_accounted_for
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestALineNothingIsSaidOfIsNotAccountedFor
//	added: 2026-12-23
func TestAFolderOfEventsIsAccountedFor(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	body := `{"session":{"id":"made-up"}}` + "\n\n" +
		`{"event":{"turn":{"texts":["made up"]}}}` + "\n" +
		`{"event":{"finding":{"kind":"FINDING_KIND_UNKNOWN_TYPE"}}}`
	path := filepath.Join(dir, "made-up.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for source, err := range lines.ReadAll(
		lines.Dir{Path: dir, Platform: "chatgpt"}) {
		if err != nil {
			t.Fatal(err)
		}
		for _, err := range source.Items {
			if err != nil {
				t.Fatal(err)
			}
		}
		got := source.Account()
		if got.Units != 4 || got.Of[stream.UnitKept] != 2 ||
			got.Of[stream.UnitBlank] != 1 ||
			got.Of[stream.UnitUnknown] != 1 || len(got.Faults()) != 0 {
			t.Errorf("%+v: %v", got, got.Faults())
		}
	}
}
