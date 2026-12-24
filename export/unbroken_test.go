// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package export

import (
	"strings"
	"testing"
)

// TestOnlyLineBreaksAreDropped writes pieces as short as one byte.
//
//	tests: unbroken.Write
//	behaviour: writes every byte but the line breaks
//	ft:id=karl.export.write.unbroken
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestAGeneratedHistoryIsWritten
//	added: 2026-12-23
func TestOnlyLineBreaksAreDropped(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	for _, piece := range []string{"{\n", "}", "\n", "a\n\nb"} {
		n, err := unbroken{&out}.Write([]byte(piece))
		if n != len(piece) || err != nil {
			t.Error(piece, n, err)
		}
	}
	if out.String() != "{}ab" {
		t.Errorf("wrote %q", out.String())
	}
}
