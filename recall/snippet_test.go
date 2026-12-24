// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"pgregory.net/rapid"
)

// snip makes a snippet of a turn.
func snip(text string, limit int, matched ...string) string {
	return Snippet(turn(text), matched, limit)
}

// TestCleaned checks that spaces collapse and nothing steers a terminal.
//
//	tests: Snippet
//	behaviour: collapses space and strips controls and escapes
//	ft:id=karl.recall.snippet.cleaned
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestCleaned(t *testing.T) {
	text := "a\n\n\t b \x1b[31;1mred\x1b[0m \x1b]0;title\x07c\x00d\u202e" +
		"e\x1b"
	if got := snip(text, 100); got != "a b red c d e" {
		t.Fatalf("%q", got)
	}
}

// TestDensest checks that the cut falls where most terms are.
//
//	tests: Snippet, densest
//	behaviour: cuts around the place where most terms are
//	ft:id=karl.recall.snippet.densest
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestDensest(t *testing.T) {
	far := strings.Repeat("x ", 200)
	text := "Kiwi " + far + "kiwi and LIME here " + far + "lime end"
	got := snip(text, 40, "kiwi", "lime")
	if !strings.Contains(got, "kiwi and LIME") ||
		!strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") {
		t.Fatalf("%q", got)
	}
}

// TestWholeWordsFirst checks that a term inside a longer word loses to the
// word itself, but is used when there is nothing else.
//
//	tests: Snippet, spots
//	behaviour: prefers a whole word to part of a longer one
//	ft:id=karl.recall.snippet.whole_words_first
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestWholeWordsFirst(t *testing.T) {
	far := strings.Repeat("x ", 100)
	got := snip("concatenate "+far+"cat end", 30, "cat")
	if !strings.HasSuffix(got, "cat end") {
		t.Fatalf("%q", got)
	}
	got = snip(far+"concatenate "+far, 30, "cat")
	if !strings.Contains(got, "concatenate") {
		t.Fatalf("%q", got)
	}
}

// TestBounds checks length, characters and controls for any text.
//
//	tests: Snippet
//	behaviour: keeps length, characters and controls in bounds
//	ft:id=karl.recall.snippet.bounds
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestBounds(t *testing.T) {
	piece := rapid.SampledFrom([]string{
		"go", " ", "é", "漢字", "👩‍👩‍👧", "\x1b[2J", "\x1b", "\r\n", "\u009b",
		"\u2066", "İ", "word", "\xff",
	})
	rapid.Check(t, func(rt *rapid.T) {
		text := strings.Join(rapid.SliceOf(piece).Draw(rt, "text"), "")
		limit := rapid.IntRange(0, 60).Draw(rt, "limit")
		got := snip(text, limit, "word", "漢", "go", strings.Repeat("go", 40))
		if len(got) > limit || !utf8.ValidString(got) ||
			strings.ContainsFunc(got, unicode.IsControl) {
			rt.Fatalf("%d: %q", limit, got)
		}
	})
}

// TestTermKept checks that a term that fits is in the snippet.
//
//	tests: Snippet
//	behaviour: keeps a term that fits in the snippet
//	ft:id=karl.recall.snippet.term_kept
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestTermPastLimit
//	added: 2026-12-22
func TestTermKept(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		side := rapid.StringOf(rapid.SampledFrom([]rune("a é漢\n")))
		text := side.Draw(rt, "before") + " needle " + side.Draw(rt, "after")
		limit := rapid.IntRange(12, 80).Draw(rt, "limit")
		got := snip(text, limit, "needle")
		if !strings.Contains(got, "needle") {
			rt.Fatalf("%q", got)
		}
	})
}

// TestCutShortCall checks that input that is not whole JSON is shown as is.
//
//	tests: Snippet
//	behaviour: shows call input that is not whole JSON as it is
//	ft:id=karl.recall.snippet.cut_short_call
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestCutShortCall(t *testing.T) {
	const cut = `{"command":"ls`
	if got := Snippet(call("Bash", cut), nil, 100); got != cut {
		t.Fatalf("%q", got)
	}
}

// TestCurlyApostrophe checks that a term is found in words written with
// the other apostrophe.
//
//	tests: Snippet, foldRune
//	behaviour: marks a word whichever apostrophe it is written with
//	ft:id=karl.recall.snippet.curly_apostrophe
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestWholeWordsFirst
//	added: 2026-12-22
func TestCurlyApostrophe(t *testing.T) {
	text := strings.Repeat("filler ", 40) + "don’t stop here"
	if got := snip(text, 40, "don't"); !strings.Contains(got, "don’t") {
		t.Errorf("got %q", got)
	}
}

// TestTermPastLimit checks a term too long for the snippet itself.
//
//	tests: Snippet, densest
//	behaviour: a term longer than the snippet is shown from its start
//	ft:id=karl.recall.snippet.term_past_limit
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestTermKept
//	added: 2026-12-22
func TestTermPastLimit(t *testing.T) {
	long := "supercalifragilisticexpialidocious"
	text := strings.Repeat("filler ", 40) + long + strings.Repeat(" tail", 40)
	got := snip(text, 16, long)
	if len(got) > 16 || !strings.Contains(got, "superca") {
		t.Errorf("got %q of %d bytes", got, len(got))
	}
}
