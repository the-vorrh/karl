// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"slices"
	"testing"
)

// TestWordsAreAsIndexed reads words that are stemmed, stopped, joined and
// said twice.
//
//	tests: Words
//	behaviour: gives stems and compounds in order, and no stop words
//	ft:id=karl.search.words
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-24
func TestWordsAreAsIndexed(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"":                                nil,
		"the and of":                      nil,
		"The ferries, and the ferry":      {"ferri", "ferri"},
		"run cmd/main.go again and again": {"run", "cmd/main.go", "again", "again"},
	} {
		if got := Words(text); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
