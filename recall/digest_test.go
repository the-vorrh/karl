// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"crypto/sha256"
	"strings"
	"testing"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// TestADigestIsOfTheToolAndTheWords holds digests, which segments keep, to
// that of the tool and the words written out whole, and apart where those
// differ.
//
//	tests: digestOf
//	behaviour: an event's digest is of its tool, its words and no more
//	ft:id=karl.recall.text.digest
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestADigestIsOfTheToolAndTheWords(t *testing.T) {
	t.Parallel()
	seen := map[digest]bool{}
	for _, e := range []*vulturev1.Event{turn("made up"), turn("made"),
		turn(strings.Repeat("made up ", 10_000)), turn(""),
		call("Read", "made up"), call("Edit", "made up"), {}} {
		sum := sha256.Sum256(
			[]byte(e.GetCall().GetTool() + "\x00" + written(e)))
		got := digestOf(e)
		if got != digest(sum[:len(got)]) {
			t.Errorf("%v is %x, not %x", e, got, sum[:len(got)])
		}
		seen[got] = true
	}
	// The empty turn and the empty event say the same nothing.
	if len(seen) != 6 {
		t.Errorf("%d digests of six sayings", len(seen))
	}
}
