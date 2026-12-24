// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// stemCases are words and their stems, taken from the published sample
// vocabulary to reach every step and exception.
var stemCases = strings.Fields(`
	caresses:caress ties:tie cries:cri gas:gas gaps:gap kiwis:kiwi
	skies:sky skis:ski news:news atlas:atlas only:onli gently:gentl
	agreed:agre proceed:proceed exceedingly:exceed feed:feed
	plastered:plaster motoring:motor sing:sing dying:die lying:lie
	inning:inning herring:herring hopping:hop hoping:hope falling:fall
	adding:add egged:egg filing:file sized:size conflated:conflat
	happy:happi enjoy:enjoy say:say youth:youth
	relational:relat conditional:condit digitizer:digit
	analogousli:analog apologi:apolog geologist:geolog fully:fulli
	hopefulness:hope formality:formal
	triplicate:triplic formative:format goodness:good electrical:electr
	revival:reviv adjustment:adjust adoption:adopt activate:activ
	rate:rate cease:ceas controll:control roll:roll
	generate:generat communication:communic arsenal:arsenal
	interval:interval universal:universal universe:univers organic:organic organ:organ
	consistency:consist knightly:knight
	pasted:paste using:use owed:owe boxing:box
	pedagogy:pedagogi religion:religion
`)

// TestStemmer checks the stemmer against words whose stems are published.
//
//	tests: stem
//	behaviour: each sample word gets its published Porter2 stem
//	ft:id=search.stem.stemmer
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestStemmer(t *testing.T) {
	for _, pair := range stemCases {
		word, want, _ := strings.Cut(pair, ":")
		if got := stem(word); got != want {
			t.Errorf("stem(%q) = %q, want %q", word, got, want)
		}
	}
	for word, want := range map[string]string{
		"'twas": "twas", "cat's'": "cat", "at": "at", "yes": "yes",
	} {
		if got := stem(word); got != want {
			t.Errorf("stem(%q) = %q, want %q", word, got, want)
		}
	}
}

// stemmed are documents that hold different forms of one word.
var stemmed = []string{
	"we deploy the service", "it deploys nightly", "deploying took long",
	"the deployment failed", "unrelated lunch",
}

// TestStemFindsForms checks that a word finds its other forms, and says
// which of them each document holds.
//
//	tests: Index.Add, Index.Search, ranking.openStem, ranking.openForms
//	behaviour: a word finds other forms of its stem and reports the form
//	ft:id=search.stem.stem_finds_forms
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestStemFindsForms(t *testing.T) {
	x := filled(stemmed...)
	for _, query := range []string{"deploy", "deploys", "Deploying"} {
		hits := x.Search(query, 10)
		if len(hits) != 4 {
			t.Fatalf("%s gave %+v", query, hits)
		}
		for _, h := range hits {
			form := []string{"deploy", "deploys", "deploying",
				"deployment"}[h.ID-1]
			if !slices.Contains(h.Matched, form) {
				t.Errorf("%s: %d matched %v", query, h.ID, h.Matched)
			}
		}
	}
}

// unstemmed are things a stemmed query must not reach.
var unstemmed = []string{
	"run the-tests now", "see src/tests.go", "pass --tests here",
	"tests2 and v1.tests", "my_tests ran", "call runTests first",
	"we asked Tests about it",
}

// TestUnstemmed checks that paths, flags, identifiers and likely names are
// not stemmed, though their parts are still found as written.
//
//	tests: reading.stemmed, group.stem, scanner.flush
//	behaviour: a path, flag, identifier or likely name is not found by stem
//	anti-test of: TestStemFindsForms
//	ft:id=search.stem.unstemmed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestUnstemmed(t *testing.T) {
	x := filled(unstemmed...)
	if got := found(x, "testing"); got != nil {
		t.Errorf("testing gave %v", got)
	}
	got := found(x, "tests")
	slices.Sort(got)
	if !slices.Equal(got, []int64{1, 2, 3, 4, 5, 6, 7}) {
		t.Errorf("tests gave %v", got)
	}
}

// opening maps a text to whether its word Running is stemmed there.
var opening = map[string]bool{
	"Running late":           true,
	"Done. Running late":     true,
	"why? Running late":      true,
	"note: Running late":     true,
	"a list\nRunning late":   true,
	"- Running late":         true,
	"**Running** late":       true,
	`he said "no." Running`:  true,
	"we love Running":        false,
	"ask, Running":           false,
	"the RUNNING total":      false,
	"東京。Running":             true,
	"saw... then Running on": false,
}

// TestCapitals checks the hint a capital gives: only one that no sentence
// called for marks a name.
//
//	tests: scanner.flush, endsSentence
//	behaviour: a capital inside a sentence stops a word being stemmed
//	ft:id=search.stem.capitals
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestCapitals(t *testing.T) {
	for text, stems := range opening {
		x := filled(text)
		if got := len(found(x, "runs")) == 1; got != stems {
			t.Errorf("%q stemmed = %v", text, got)
		}
		if len(found(x, "running")) != 1 {
			t.Errorf("%q does not find the word as written", text)
		}
	}
}

// TestExactFirst checks that the word as written outranks its other forms
// in documents alike in every other way, even when it is the rarer use.
//
//	tests: ranking.openStem, ranking.score
//	behaviour: an exact match scores above a match by stem only
//	ft:id=search.stem.exact_first
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestUnstemmed
//	added: 2026-12-22
func TestExactFirst(t *testing.T) {
	x := filled("builds pass", "building pass", "build pass",
		"builds pass", "builds pass")
	for query, first := range map[string]int64{
		"builds": 1, "building": 2, "build": 3,
	} {
		hits := x.Search(query, 5)
		if len(hits) != 5 || hits[0].ID != first ||
			hits[0].Score <= hits[len(hits)-1].Score {
			t.Errorf("%s gave %+v", query, hits)
		}
	}
}

// TestUnusualWord checks that a word no one else uses is found as it is,
// whatever the stemmer makes of it.
//
//	tests: Index.Search, stem
//	behaviour: an unusual word is found by itself and marked as written
//	ft:id=search.stem.unusual_word
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestUnstemmed
//	added: 2026-12-22
func TestUnusualWord(t *testing.T) {
	x := filled("such disingenerosity", "other things")
	hits := x.Search("disingenerosity", 2)
	if len(hits) != 1 || !slices.Equal(hits[0].Matched,
		[]string{"disingenerosity"}) {
		t.Errorf("hits = %+v", hits)
	}
}

// phrased are searched for phrases with little words in them.
var phrased = []string{
	"the king of the hill", "king over that hill", "king of hill",
	"the hill of the king", "to be or not", "be kind or not", "not yet",
}

// keptApart map a phrase to the documents of phrased where its kept words
// stand at its distances.
var keptApart = map[string][]int64{
	`"king of the hill"`:    {1, 2},
	`"king of hill"`:        {3},
	`"the king of the"`:     {1, 2, 3, 4},
	`"to be or not"`:        {5, 6, 7},
	`"be kind or not"`:      {6},
	`"of the" hill`:         {1, 2, 3, 4},
	`"of the"`:              nil,
	`the of and`:            nil,
	`"the hill of the" not`: {1, 2, 3, 4},
}

// TestPhraseDistances checks that a stop word in a phrase holds its place.
//
//	tests: query.quoted, ranking.phraseIn, reading.take
//	behaviour: a phrase keeps the distances across its stop words
//	ft:id=search.stem.phrase_distances
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestPhraseDistances(t *testing.T) {
	x := filled(phrased...)
	for query, want := range keptApart {
		got := found(x, query)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s gave %v, want %v", query, got, want)
		}
	}
}

// TestStopWords checks that stop words are not indexed, but are counted
// in the length, which is how much was written.
//
//	tests: reading.take, isStop
//	behaviour: stop words are not terms but do count in a document's length
//	ft:id=search.stem.stop_words
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestShownStops
//	added: 2026-12-22
func TestStopWords(t *testing.T) {
	terms, words := termsOf("The cat and the hat, it's not on it.")
	for _, term := range []string{"the", "and", "it's", "it", "on"} {
		if terms[term] {
			t.Errorf("%q was indexed", term)
		}
	}
	if words != 9 || !terms["not"] || !terms["cat"] {
		t.Errorf("%d words in %v", words, terms)
	}
}

// vocabularyPieces are words of prose and of software, some of them
// awkward.
var vocabularyPieces = []string{
	"the", "The", "and", "of", "it's", "to", "not", "running", "Runs",
	"run.", "deploy,", "deployed", "ada's", "Ada", "happily", "ß", "ÉCOLE",
	"ΣΟΦΟΣ", "don’t", "v2's", "1's", "rc-v0.2.1", "--dry-run", "--of",
	"a/b.go:7", "maxLimit", "to-do", "東京", "c++", "\u0345x", "İ",
}

// drawProse draws words of those pieces.
func drawProse(t *rapid.T, label string, most int) []string {
	piece := rapid.SampledFrom(vocabularyPieces)
	return rapid.SliceOfN(piece, 0, most).Draw(t, label)
}

// TestEveryWordFound checks that each word indexed finds its document.
//
//	tests: Index.Add, Index.Search, scan
//	behaviour: every indexed word is found by searching for it alone
//	ft:id=search.stem.every_word_found
//	ft:role=property
//	ft:inputs=seeded-rng
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestStopWords
//	added: 2026-12-22
func TestEveryWordFound(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		text := strings.Join(drawProse(t, "text", 12), " ") +
			rapid.String().Draw(t, "any")
		x := filled(text)
		scan(text, func(g group) {
			for _, w := range g.words {
				if !isStop(w) && len(x.Search(w, 1)) != 1 {
					t.Fatalf("%q of %q is not found", w, text)
				}
			}
		})
	})
}

// TestStopWordsChangeNothing checks that leaving out the stop words of a
// loose query written small gives the same answer. One written with a
// capital may be a name, and is kept.
//
//	tests: query.take, query.seek
//	behaviour: removing small stop words from a loose query changes nothing
//	ft:id=search.stem.stop_words_change_nothing
//	ft:role=property
//	ft:inputs=seeded-rng
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestShownStops
//	added: 2026-12-22
func TestStopWordsChangeNothing(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		x := New()
		for i := range rapid.IntRange(1, 8).Draw(t, "docs") {
			doc := drawProse(t, "doc", 10)
			x.Add(int64(i), strings.Join(doc, " "))
		}
		// A capital would change with what comes before it.
		asked := slices.DeleteFunc(drawProse(t, "query", 6),
			func(w string) bool { return w != strings.ToLower(w) })
		kept := slices.DeleteFunc(slices.Clone(asked), func(w string) bool {
			return isStop(fold(trim(w)))
		})
		full := strings.Join(asked, " ")
		same(t, full, x.Search(full, 10),
			x.Search(strings.Join(kept, " "), 10))
	})
}

// shownCases map a query to the documents of shownTexts it must find.
var shownCases = map[string][]int64{
	"Will":               {1, 4},
	"ask Will":           {1, 4},
	"IT":                 {2, 4},
	"the IT desk":        {2, 4},
	`"The Who"`:          {5},
	"did we see The Who": {5},
}

// shownTexts hold stop words written as names, and one, the fourth, with
// them at a sentence's start in capitals.
var shownTexts = []string{
	"we asked Will about it", "call the IT desk", "i will, and it is",
	"WILL IT RUN", "we saw The Who play",
}

// TestShownStops checks that a stop word written as a name or an acronym
// is indexed, and looked for when a query writes it so.
//
//	tests: scanner.flush, shouted, reading.take, query.take
//	behaviour: a stop word written as a name or acronym can be found
//	ft:id=search.stem.shown_stops
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestShownStops(t *testing.T) {
	x := filled(shownTexts...)
	for query, want := range shownCases {
		got := found(x, query)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%q gave %v, want %v", query, got, want)
		}
	}
}

// TestSmallStops checks that a stop word written small, or with the
// capital a sentence or the word itself asks for, stays unindexed.
//
//	tests: scanner.flush, shouted
//	behaviour: an ordinary stop word is neither indexed nor looked for
//	anti-test of: TestShownStops
//	ft:id=search.stem.small_stops
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestSmallStops(t *testing.T) {
	x := filled("Will it run", "so I did", "The end")
	for _, query := range []string{"will", "I", "it", "the end of it", "did"} {
		for _, id := range found(x, query) {
			if query != "the end of it" || id != 3 {
				t.Errorf("%q gave %d", query, id)
			}
		}
	}
}

// edged are words that each sit where a rule, or an exception to one, is
// decided, their stems worked by hand from the published description.
var edged = strings.Fields(`
	cry:cri 's:'s ied:ie ies:ie eed:eed aed:a byed:by
	bowing:bow reseed:rese communicating:communic inned:in rubbed:rub
	overlived:overliv bayo:bayo possibly:possibl family:famili
	informative:inform decorative:decor opinion:opinion
`)

// TestStemmerWhereRulesEnd stems words at the edges of the rules.
//
//	tests: stem, isEnglish
//	behaviour: each rule ends where the published description ends it
//	anti-test of: TestStemmer
//	ft:id=karl.search.stem.edges
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestStemmerWhereRulesEnd(t *testing.T) {
	t.Parallel()
	for _, pair := range edged {
		word, want, _ := strings.Cut(pair, ":")
		if got := stem(word); got != want {
			t.Errorf("stem(%q) = %q, want %q", word, got, want)
		}
	}
	// Only small English letters and apostrophes are stemmed.
	for word, want := range map[string]bool{
		"fizz": true, "don't": true, "a1": false, "a{": false,
		"é": false, "": false,
	} {
		if isEnglish(word) != want {
			t.Errorf("isEnglish(%q) is not %v", word, want)
		}
	}
}

// TestWhatIsNotStemmed gives words the stemmer is not for: the little ones,
// and those with more in them than English letters.
//
//	tests: stemForm
//	behaviour: a stop word or a name with digits has no stem of its own
//	anti-test of: TestStemFindsForms
//	ft:id=karl.search.stem.not
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatIsNotStemmed(t *testing.T) {
	t.Parallel()
	for _, word := range []string{"does", "a1s", "東京"} {
		if s, differs := stemForm(word); differs || s != "" {
			t.Errorf("%q has the stem %q", word, s)
		}
	}
	if s, differs := stemForm("deploys"); !differs || s != "deploy" {
		t.Errorf("deploys has the stem %q", s)
	}
}
