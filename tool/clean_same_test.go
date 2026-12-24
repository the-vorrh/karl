// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package tool

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// TestCleanIsAsItWas cleans random texts as always running the replacer of
// line endings did.
//
//	tests: clean
//	behaviour: ends lines as before while copying only when there is cause
//	ft:id=karl.tool.text.clean_is_as_it_was
//	ft:role=correctness
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=a comparison with the code it replaced
//	added: 2026-12-23
func TestCleanIsAsItWas(t *testing.T) {
	t.Parallel()
	letters := []string{"a", " ", "é", "\r", "\n", "\t", "\u0085",
		"\u2028", "\u2029", "\x1b[31m", "\u200d", "\u200e", "\xff"}
	old := func(text string) string {
		text = strings.ToValidUTF8(text, "�")
		text = escapes.ReplaceAllString(text, "")
		return strings.Map(visible, breaks.Replace(text))
	}
	for n := range uint64(2000) {
		random := rand.New(rand.NewPCG(n, 47))
		var b strings.Builder
		for range random.IntN(12) {
			b.WriteString(letters[random.IntN(len(letters))])
		}
		if got, want := clean(b.String()), old(b.String()); got != want {
			t.Fatalf("%q: %q, want %q", b.String(), got, want)
		}
	}
}
