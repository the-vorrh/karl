// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// oldSpots is spots as it was when it folded a whole text at once.
func oldSpots(text string, terms []string) []spot {
	var b strings.Builder
	var at, from []int
	for i, r := range text {
		at, from = append(at, b.Len()), append(from, i)
		b.WriteRune(foldRune(r))
	}
	at, from = append(at, b.Len()), append(from, len(text))
	whole := b.String()
	original := func(n int) int {
		i, _ := slices.BinarySearch(at, n)
		return from[i]
	}
	var words, every []spot
	for n, term := range terms {
		term = strings.Map(foldRune, term)
		past, found := 0, 0
		for term != "" && found < perTerm {
			i := strings.Index(whole[past:], term)
			if i < 0 {
				break
			}
			begin := past + i
			past = begin + len(term)
			s := spot{original(begin), original(past), n}
			found++
			if alone(text, s) {
				words = append(words, s)
			}
			every = append(every, s)
		}
	}
	if len(words) > 0 {
		every = words
	}
	slices.SortFunc(every, func(a, b spot) int {
		return cmp.Or(a.from-b.from, a.to-b.to)
	})
	return every
}

// letters are what random texts are made of: among them some that fold to
// more bytes or fewer, and a byte that is no UTF-8.
var letters = []string{"a", "a", "A", "b", " ", " ", "_", "1", ".", "’",
	"'", "İ", "i", "K", "k", "ſ", "s", "é", "É", "日", "🙂", "\n",
	"\u00a0", "\u0085", "\t", "\x1b[31m", "\x1b", "\u200d", "\xff"}

// scrawl is so many random letters.
func scrawl(random *rand.Rand, n int) string {
	var b strings.Builder
	for range n {
		b.WriteString(letters[random.IntN(len(letters))])
	}
	return b.String()
}

// TestWindowsFindTheSpotsAWholeTextGave folds random texts in windows of
// many sizes and finds the places that folding each whole did.
//
//	tests: Snippet, spots
//	behaviour: finds the same places however small the window folded
//	ft:id=karl.recall.snippet.windows_find_the_same_spots
//	ft:role=correctness
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=a comparison with the code it replaced
//	added: 2026-12-23
func TestWindowsFindTheSpotsAWholeTextGave(t *testing.T) {
	t.Parallel()
	for n := range uint64(3000) {
		random := rand.New(rand.NewPCG(n, 41))
		text := scrawl(random, random.IntN(60))
		var terms []string
		for range 1 + random.IntN(3) {
			terms = append(terms, scrawl(random, random.IntN(4)))
		}
		size := 1 + random.IntN(20)
		got, want := spotsBy(text, terms, size), oldSpots(text, terms)
		if !slices.Equal(got, want) {
			t.Fatalf("seed %d, %q in %q by %d: %v, want %v", n, terms,
				text, size, got, want)
		}
	}
}

// TestATermIsWeighedNoMoreOftenAcrossWindows stops at the most places a
// term may have, wherever the windows fall.
//
//	tests: spots
//	behaviour: keeps the first thousand places of a term across windows
//	ft:id=karl.recall.snippet.a_term_is_capped_across_windows
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestWindowsFindTheSpotsAWholeTextGave
//	added: 2026-12-23
func TestATermIsWeighedNoMoreOftenAcrossWindows(t *testing.T) {
	t.Parallel()
	texts := []string{strings.Repeat("a ", perTerm+200),
		strings.Repeat("a", 2*perTerm+201)}
	for _, text := range texts {
		for _, terms := range [][]string{{"a"}, {"aa", "a"}} {
			got, want := spotsBy(text, terms, 17), oldSpots(text, terms)
			if !slices.Equal(got, want) {
				t.Errorf("%q: %d places, want %d", terms, len(got),
					len(want))
			}
		}
	}
}

// TestOneLineIsAsItWas makes one line of random texts as splitting them
// into their words and joining those did.
//
//	tests: Snippet, oneLine
//	behaviour: joins the words of a text as before, in one pass
//	ft:id=karl.recall.snippet.one_line_is_as_it_was
//	ft:role=correctness
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=a comparison with the code it replaced
//	added: 2026-12-23
func TestOneLineIsAsItWas(t *testing.T) {
	t.Parallel()
	old := func(text string) string {
		text = strings.ToValidUTF8(text, "�")
		text = escapes.ReplaceAllString(text, " ")
		return strings.Join(strings.Fields(
			strings.Map(printable, text)), " ")
	}
	for n := range uint64(3000) {
		text := scrawl(rand.New(rand.NewPCG(n, 43)), int(n%40))
		if got, want := oneLine(text), old(text); got != want {
			t.Fatalf("%q: %q, want %q", text, got, want)
		}
	}
}
