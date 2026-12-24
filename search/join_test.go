// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// cuts are texts and every term each gives, with the word it starts at and
// how many it covers: what is cut and joined at each place, and no more.
var cuts = map[string]string{
	// Pieces of a path, and what a lone mark between them does not give.
	"ab/cd.ef":    "ab@0+1 ab/cd.ef@0+3 cd@1+1 cd.ef@1+2 ef@2+1",
	"x/(go.mod)":  "go@1+1 go.mod@1+2 mod@2+1 x@0+1",
	"ab/_/cd":     "ab@0+1 ab/_/cd@0+2 cd@1+1",
	"x/'go.mod":   "go.mod@1+2 go@1+1 mod@2+1 x/'go.mod@0+3 x@0+1",
	"a.go/~/b.go": "a.go@0+2 a.go/~/b.go@0+4 b@2+1 b.go@2+2 go@1+1 go@3+1",
	"index.go#L12": "go@1+1 index@0+1 index.go@0+2 index.go#l12@0+3 " +
		"l12@2+1",
	// Characters of an unspaced run, and each neighbouring pair of them.
	"東京都": "京@1+1 京都@1+2 東@0+1 東京@0+2 都@2+1",
	// Versions: after a dash, never inside a word, and not before a
	// letter. A version has a dot, with digits on both sides of it.
	"go1.27.5": "27@1+1 5@2+1 go1@0+1 go1.27.5@0+3",
	"rc-1.2.3": "1@1+1 1.2.3@1+3 2@2+1 3@3+1 rc@0+1 rc-1.2.3@0+4",
	"x-1.9":    "1@1+1 1.9@1+2 9@2+1 x@0+1 x-1.9@0+3",
	"x-v2":     "v2@1+1 x@0+1 x-v2@0+2",
	"x-.5":     "5@1+1 x@0+1 x-.5@0+2",
	"x-1.x5":   "1@1+1 x@0+1 x-1.x5@0+3 x5@2+1",
	"x-1.5.-y": "1@1+1 1.5@1+2 5@2+1 x@0+1 x-1.5.-y@0+4 y@3+1",
	"x-1.5b":   "1@1+1 5b@2+1 x@0+1 x-1.5b@0+3",
	// A hash of sixteen is long enough to be quoted short, and one of
	// fifteen is not. Nor is a long word that is not all hex.
	"1f0c2e9a5b7d4c3e": "1f0c2e9@0+1 1f0c2e9a@0+1 1f0c2e9a5b7d@0+1 " +
		"1f0c2e9a5b7d4c3e@0+1",
	"1f0c2e9a5b7d4c3":     "1f0c2e9a5b7d4c3@0+1",
	"deadbeefdeadbeef12z": "deadbeefdeadbeef12z@0+1",
}

// TestWhatARunIsCutInto gives each text its terms, and no others.
//
//	tests: compoundGroup, splits, builder.versions, versionLength, isHash
//	behaviour: paths, versions and hashes are cut where they should be only
//	anti-test of: TestTokens
//	ft:id=karl.search.join.cut
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatARunIsCutInto(t *testing.T) {
	t.Parallel()
	for text, want := range cuts {
		found, _ := occurrences(text)
		var got []string
		for _, o := range found {
			got = append(got,
				fmt.Sprintf("%s@%d+%d", o.term, o.at, o.width))
		}
		slices.Sort(got)
		wanted := strings.Fields(want)
		slices.Sort(wanted)
		if !slices.Equal(got, wanted) {
			t.Errorf("%q gives %q", text, got)
		}
	}
}

// TestTheLongestKept gives a word, a run and a part of one each just as
// long as may be kept.
//
//	tests: compoundGroup, builder.add
//	behaviour: what is exactly as long as may be is kept
//	anti-test of: TestTokens
//	ft:id=karl.search.join.longest
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestTheLongestKept(t *testing.T) {
	t.Parallel()
	word := strings.Repeat("x", maxWord)
	if got, _ := termsOf(word); !got[word] {
		t.Error("the longest word was dropped")
	}
	piece := strings.Repeat("abcdefg_", maxJoin/8-1) + "abcdefgh"
	if len(piece) != maxJoin || compoundGroup(piece).whole != piece {
		t.Error("the longest run was not kept whole", len(piece))
	}
	if got, _ := termsOf("x/" + piece); !got[piece] {
		t.Error("the longest part of a run was dropped")
	}
}
