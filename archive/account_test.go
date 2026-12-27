// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package archive

import (
	"testing"

	"github.com/the-vorrh/karl/stream"
)

// TestEveryMessageHeaderIsAccountedFor counts the messages two copies of a
// conversation open: each given, or left for being in both.
//
//	tests: ReadAll, Source.Account
//	behaviour: accounts for every message of every copy of a conversation
//	ft:id=karl.archive.account.every_header_is_accounted_for
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestALineNothingIsSaidOfIsNotAccountedFor
//	added: 2026-12-23
func TestEveryMessageHeaderIsAccountedFor(t *testing.T) {
	t.Parallel()
	said1 := said{"OPERATOR", "made up"}
	said2 := said{"assistant", "made up too"}
	said3 := said{"assistant", "made up another way"}
	one := put(t, t.TempDir(), "01-window.md",
		imported("c1", said1, said2))
	two := put(t, t.TempDir(), "01-window.md",
		imported("c1", said1, said3))
	for source, err := range ReadAll(Dir{Path: one, Name: "a"},
		Dir{Path: two, Name: "b"}) {
		if err != nil {
			t.Fatal(err)
		}
		items(t, source)
		got := source.Account()
		if got.Units != 4 || got.Of[stream.UnitKept] != 3 ||
			got.Of[stream.UnitLeft] != 1 || got.Loss[leftCopy] != 1 ||
			len(got.Faults()) != 0 {
			t.Errorf("%+v: %v", got, got.Faults())
		}
	}
}
