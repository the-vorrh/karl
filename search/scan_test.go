// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

// occurrences reads text into its terms, ordered by term and position, all
// held at once, and counts its words. It is what a text read in parts is
// held to.
func occurrences(text string) ([]occurrence, uint32) {
	r := readingOf(text, 0)
	return once(r.found), r.words
}

// tokenCase is a text and what indexing it must and must not give.
type tokenCase struct {
	// text is what is indexed.
	text string
	// want lists terms that must be there, split at spaces.
	want string
	// absent lists terms that must not be.
	absent string
	// words is the length the document must count as.
	words uint32
}

// tokenCases are the shapes the tokenizer exists for.
var tokenCases = []tokenCase{
	{"rc-v0.2.1", "rc-v0.2.1 v0.2.1 0.2.1 rc v0 2 1", "rc-v0", 4},
	{"Run it with --dry-run.", "--dry-run dry-run dry run", "run. it with",
		5},
	{"is it go.mod?", "go.mod go mod", "go.mod? is it", 4},
	{"see 1f0c2e9a:42,", "1f0c2e9a:42 1f0c2e9a 42", "42,", 3},
	{"max_limit", "max_limit max limit", "", 2},
	{"parseHTTPRequest", "parsehttprequest parse http request", "", 3},
	{"userIDs IOError", "userids user ids io error", "i ds", 4},
	{"S3Bucket 1F0C2E", "s3 bucket 1f0c2e", "f0 c2", 3},
	{"/usr/local/bin/", "/usr/local/bin usr/local/bin usr bin",
		"bin/ /usr/local/bin/", 3},
	{"search/index.go:12", "search/index.go:12 index.go search index 12",
		"go:12", 4},
	{"https://ex.org/a.git?ref=v2#L10",
		"https://ex.org/a.git?ref=v2#l10 ex.org/a.git?ref=v2#l10 " +
			"ex.org a.git ref v2 l10 https", "a", 8},
	{"Don’t don't", "don't", "don’t don t", 2},
	{"ΣΟΦΟΣ σοφος Éclair", "σοφοσ éclair", "σοφος Éclair", 3},
	{"@types/node", "@types/node @types types node", "", 2},
	{"C++ and C#.", "c++ c# c", "c#. and", 3},
	{"...and --- then 'quoted'", "quoted", ".and --- and then", 3},
	{".env ~/notes $HOME #12", ".env env ~/notes notes $home #12", "", 4},
	{"GOMAXPROCS=2", "gomaxprocs=2 gomaxprocs 2", "", 2},
	{"東京都", "東 京 都 東京 京都", "東京都", 3},
	{"go.modをサーバー", "go.mod go mod を サ ー サー バー",
		"go.modを", 7},
	{"Ada's go.mod’s", "ada's ada go.mod's go.mod mod's mod go", "ada’s", 3},
	{"it's don't JAMES'", "don't james", "it it's don t james'", 3},
	{"1's v2’s e\u0301's", "1's 1 v2's v2 e\u0301's e\u0301", "s", 3},
	{"!!! () — 🙂 \xff", "", "!!! — 🙂", 0},
}

// termsOf is the set of terms a text is indexed under.
func termsOf(text string) (map[string]bool, uint32) {
	found, words := occurrences(text)
	terms := map[string]bool{}
	for _, o := range found {
		terms[o.term] = true
	}
	return terms, words
}

// TestTokens checks each shape of text against its terms and length.
//
//	tests: scan, occurrences
//	behaviour: each shape of text gives its terms and length
//	ft:id=search.scan.tokens
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestTokens(t *testing.T) {
	for _, c := range tokenCases {
		terms, words := termsOf(c.text)
		for _, want := range strings.Fields(c.want) {
			if !terms[want] {
				t.Errorf("%q lacks %q in %v", c.text, want, terms)
			}
		}
		for _, absent := range strings.Fields(c.absent) {
			if terms[absent] {
				t.Errorf("%q should not give %q", c.text, absent)
			}
		}
		if words != c.words {
			t.Errorf("%q has %d words, want %d", c.text, words, c.words)
		}
	}
}

// TestHashForms checks that long and quoted short hashes meet.
//
//	tests: builder.hashes
//	behaviour: long and short hashes meet, other words do not
//	ft:id=search.scan.hash_forms
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestTokens
//	added: 2026-12-22
func TestHashForms(t *testing.T) {
	full := "1f0c2e9a5b7d4c3e2f1a0b9c8d7e6f5a4b3c2d1e"
	terms, words := termsOf("commit " + full)
	for _, want := range []string{full, full[:7], full[:8], full[:12]} {
		if !terms[want] {
			t.Errorf("lacks %q", want)
		}
	}
	if words != 2 {
		t.Errorf("words = %d, want 2", words)
	}
	terms, _ = termsOf("12345678901234567890 abcdefabcdefabcdefab")
	if terms["1234567"] || terms["abcdefa"] {
		t.Error("a number or a word was taken for a hash")
	}
}

// repetitive are texts in which one term could be taken twice from one
// place, which would also save an index that does not load.
var repetitive = []string{
	"--verbose a.b.c v1.2.3 x://y.z/y.z", "/a/a/a 東東東",
	"1's and 0's", "v2’s x.v2's", "e\u0301's ab_'s ab''s",
}

// TestCompoundOnce checks that one occurrence is never counted twice.
//
//	tests: once
//	behaviour: no term sits twice in one place
//	ft:id=search.scan.compound_once
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestCompoundOnce(t *testing.T) {
	for _, text := range repetitive {
		found, _ := occurrences(text)
		for i := 1; i < len(found); i++ {
			same := found[i].term == found[i-1].term
			if same && found[i].at == found[i-1].at {
				t.Errorf("%q twice at %d", found[i].term, found[i].at)
			}
		}
	}
}

// TestOversize checks that blobs are bounded and the rest still found.
//
//	tests: compoundGroup, pairGroup
//	behaviour: blobs are bounded and their neighbours kept
//	ft:id=search.scan.oversize
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestTokens
//	added: 2026-12-22
func TestOversize(t *testing.T) {
	// A run of stop words too long to keep whole still holds its places.
	run := strings.Repeat("of.", maxJoin) + " kept"
	if got := found(filled(run), `"`+run+`"`); len(got) != 1 {
		t.Errorf("a long run of stop words gave %v", got)
	}
	blob := strings.Repeat("x", maxWord+1)
	long := strings.Repeat("dir/", maxJoin) + "leaf.go"
	pile := "東" + strings.Repeat("\u3099", maxJoin)
	found, _ := occurrences(blob + " " + long + " " + pile + " after")
	for _, o := range found {
		if len(o.term) > maxJoin || o.term == blob {
			t.Errorf("term of %d bytes", len(o.term))
		}
	}
	has := func(term string) bool {
		return slices.ContainsFunc(found, func(o occurrence) bool {
			return o.term == term
		})
	}
	if !has("after") || !has("leaf.go") {
		t.Error("words beside a blob were lost")
	}
}

// shapes are the places a rune is tried in: alone, at either end of a
// word, inside one, before the s of a possessive, behind a mark that
// stays at the front of a run, and after a character written unspaced.
var shapes = []string{"%", "%qx", "qx%", "q%x", "1%s", "Qx%Qx", "q%",
	"~%qx", "$%q", "-%", "東%", "東%q"}

// TestEveryRune checks that each word a text gives can be read back from
// the word itself: for every mark, number and letter with a case, and for
// one in 31 of the letters with none. Those are over 120,000, and scan
// tells one from another only by its script and its length.
//
//	tests: scan, fold, splitWords, isWordRune
//	behaviour: every word cut from a text reads back as itself, any kind of rune
//	ft:id=search.scan.every_rune
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-22
func TestEveryRune(t *testing.T) {
	wrong := 0
	for r := rune(0); r <= unicode.MaxRune && wrong < 10; r++ {
		if !worded(r) || caseless(r) && r%31 != 0 {
			continue
		}
		for _, shape := range shapes {
			text := strings.ReplaceAll(shape, "%", string(r))
			scan(text, func(g group) {
				for _, w := range g.words {
					if !isStop(w) && !readsBack(w) {
						t.Errorf("%U in %q gave %q", r, text, w)
						wrong++
					}
				}
			})
		}
	}
}

// caseless reports whether a rune is a letter with no case, which folding
// leaves as it is.
func caseless(r rune) bool {
	return unicode.Is(unicode.Lo, r) && foldRune(r) == r
}

// worded reports whether a rune could be in a word or hold words together,
// which are the only ones that could cut one oddly.
func worded(r rune) bool {
	return unicode.In(r, unicode.L, unicode.M, unicode.N) ||
		strings.ContainsRune(joiners, r)
}

// readsBack reports whether a word, scanned by itself, is still a word.
func readsBack(word string) bool {
	found := false
	scan(word, func(g group) {
		found = found || slices.Contains(g.words, word)
	})
	return found
}

// edgeCases are texts that sit where a rule of the tokenizer ends.
var edgeCases = []tokenCase{
	// Two capitals are an acronym, one is not, and nor is a small letter
	// among them.
	{"IT desk", "it desk", "", 2},
	{"A grade", "grade", "a", 2},
	{"THe end", "end", "the", 2},
	// A number's apostrophe is its own only before the s of a possessive.
	{"5'x 2's3", "5 x 2 s3", "", 4},
	// A capital after a digit begins a word if a small letter follows.
	{"x2Go", "x2 go", "", 2},
	// What a sentence leaves at either end of a run is cut away.
	{"1+ 2# =go ...rest", "1 2 go rest", "1+ 2# =go ...rest", 4},
	// A character as long as a word may be is kept whole.
	{"𠀀" + strings.Repeat("\u0301", (maxWord-4)/2),
		"𠀀" + strings.Repeat("\u0301", (maxWord-4)/2), "", 1},
	// One longer is cut back to the last whole rune that fits.
	{"東" + strings.Repeat("\u0301", maxWord),
		"東" + strings.Repeat("\u0301", (maxWord-3)/2), "", 1},
}

// TestTokensAtTheEdges checks texts where a rule of the tokenizer ends.
//
//	tests: shouted, isApostrophe, startsWord, trimRight, trimLeft, clip
//	behaviour: each rule of cutting words ends where it says it does
//	anti-test of: TestTokens
//	ft:id=karl.search.scan.edges
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestTokensAtTheEdges(t *testing.T) {
	t.Parallel()
	for _, c := range edgeCases {
		terms, words := termsOf(c.text)
		for _, want := range strings.Fields(c.want) {
			if !terms[want] {
				t.Errorf("%q lacks %q in %v", c.text, want, terms)
			}
		}
		for _, absent := range strings.Fields(c.absent) {
			if terms[absent] {
				t.Errorf("%q should not give %q", c.text, absent)
			}
		}
		if words != c.words {
			t.Errorf("%q has %d words, want %d", c.text, words, c.words)
		}
	}
}
