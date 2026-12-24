// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"math"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// plain are words that splitting at spaces and lowering are enough for, so
// the oracle stays independent of the tokenizer.
var plain = []string{"ab", "cd", "Ef", "gh", "ÉT", "ij", "kl", "run",
	"runs", "running", "task", "tasks", "the", "of", "to", "and"}

// owned are what documents may also hold: possessives of some of them.
var owned = append([]string{"ab's", "Cd’s", "ét'S", "task's"}, plain...)

// little are the stop words the oracle knows of.
var little = []string{"the", "of", "to", "and"}

// roots are the stems of the words that have one, written out by hand.
var roots = map[string]string{
	"ab": "ab", "cd": "cd", "ef": "ef", "gh": "gh", "ij": "ij",
	"kl": "kl", "run": "run", "runs": "run", "running": "run",
	"task": "task", "tasks": "task", "ab's": "ab", "cd's": "cd",
	"task's": "task",
}

// stop reports whether the oracle passes over a word.
func stop(word string) bool { return slices.Contains(little, word) }

// means reports whether a word of a document counts as a term.
func means(word, term string) bool {
	return word == term || word == term+"'s"
}

// fields lowers words as the oracle keeps them.
func fields(words []string) []string {
	text := strings.ToLower(strings.Join(words, " "))
	return strings.Fields(strings.ReplaceAll(text, "’", "'"))
}

// oracle is the brute force answer: every document, read afresh.
type oracle map[int64][]string

// trimmed is a phrase without the stop words at its ends.
func trimmed(phrase []string) []string {
	for len(phrase) > 0 && stop(phrase[0]) {
		phrase = phrase[1:]
	}
	for len(phrase) > 0 && stop(phrase[len(phrase)-1]) {
		phrase = phrase[:len(phrase)-1]
	}
	return phrase
}

// holds reports whether the kept words of a phrase appear at their
// distances. Any word stands where the phrase has a stop word.
func holds(doc, phrase []string) bool {
	fits := func(word, asked string) bool {
		return stop(asked) || means(word, asked)
	}
	for i := 0; i+len(phrase) <= len(doc); i++ {
		if slices.EqualFunc(doc[i:i+len(phrase)], phrase, fits) {
			return true
		}
	}
	return len(phrase) == 0
}

// term is one thing a document is scored on: how often it has it, and in
// how many documents it is counted.
type term struct {
	// count is how often a document has it.
	count func(doc []string) float64
	// found is in how many documents, which for a stem may count twice.
	found float64
	// weight is how much it counts.
	weight float64
}

// tally counts the words of a document that pass.
func tally(doc []string, pass func(string) bool) float64 {
	n := 0.0
	for _, w := range doc {
		if pass(w) {
			n++
		}
	}
	return n
}

// having counts the documents with a word that passes.
func (o oracle) having(pass func(string) bool) float64 {
	n := 0.0
	for _, doc := range o {
		if slices.ContainsFunc(doc, pass) {
			n++
		}
	}
	return n
}

// exact is the term for a word as written.
func (o oracle) exact(word string) term {
	is := func(w string) bool { return means(w, word) }
	return term{
		count:  func(doc []string) float64 { return tally(doc, is) },
		found:  o.having(is),
		weight: 1,
	}
}

// stemmed is the term for a stem: the word spelled so, and other words
// with that stem. asked are the loose words that have it. It has none when
// it would only say the word again.
func (o oracle) stemmed(s string, asked []string) (term, bool) {
	bare := func(w string) bool { return means(w, s) }
	other := func(w string) bool { return roots[w] == s && !means(w, s) }
	differs := func(w string) bool { return w != s }
	if o.having(other) == 0 && !slices.ContainsFunc(asked, differs) {
		return term{}, false
	}
	return term{
		count: func(doc []string) float64 {
			return tally(doc, bare) + tally(doc, other)
		},
		found:  min(o.having(bare)+o.having(other), float64(len(o))),
		weight: stemShare,
	}, true
}

// score is the textbook BM25 of one document.
func (o oracle) score(id int64, terms []term) float64 {
	length := func(doc []string) float64 { return float64(len(doc)) }
	total := 0.0
	for _, doc := range o {
		total += length(doc)
	}
	mean := total / float64(len(o))
	long := 1.0
	if mean > 0 {
		long = length(o[id]) / mean
	}
	norm := k1 * (1 - b + b*long)
	score := 0.0
	for _, t := range terms {
		tf := t.count(o[id])
		if tf == 0 {
			continue
		}
		rare := 1 + (float64(len(o))-t.found+0.5)/(t.found+0.5)
		score += t.weight * math.Log(rare) * tf * (k1 + 1) / (tf + norm)
	}
	return score
}

// asking is a query as the oracle reads it.
type asking struct {
	// words are the distinct kept words, phrase first.
	words []string
	// stems are the stems of the loose words, each once.
	stems []string
	// by lists the loose words having each stem.
	by map[string][]string
}

// read takes apart loose words and a phrase.
func read(loose, phrase []string) asking {
	q := asking{by: map[string][]string{}}
	for _, w := range slices.Concat(phrase, loose) {
		if !stop(w) && !slices.Contains(q.words, w) {
			q.words = append(q.words, w)
		}
	}
	for _, w := range loose {
		s, has := roots[w]
		if !has || stop(w) {
			continue
		}
		if q.by[s] == nil {
			q.stems = append(q.stems, s)
		}
		q.by[s] = append(q.by[s], w)
	}
	return q
}

// matched lists what a document holds of a query: the words, then each
// stem spelled out, then the other words of those stems.
func (q asking) matched(doc []string) []string {
	var found []string
	has := func(term string) bool {
		return slices.ContainsFunc(doc, func(w string) bool {
			return means(w, term)
		})
	}
	for _, w := range q.words {
		if has(w) {
			found = append(found, w)
		}
	}
	for _, s := range q.stems {
		if !slices.Contains(q.words, s) && has(s) {
			found = append(found, s)
		}
	}
	for _, s := range q.stems {
		found = append(found, q.forms(s, doc)...)
	}
	return found
}

// forms lists, in order, the words of a stem in a document that were not
// asked for and are not the stem itself. They are named only when one of
// them is what matches by stem, which a possessive of the stem is not.
func (q asking) forms(s string, doc []string) []string {
	other := func(w string) bool { return roots[w] == s && !means(w, s) }
	if !slices.ContainsFunc(doc, other) {
		return nil
	}
	var forms []string
	for _, w := range doc {
		if roots[w] == s && w != s && !slices.Contains(q.words, w) {
			forms = append(forms, w)
		}
	}
	slices.Sort(forms)
	return slices.Compact(forms)
}

// terms lists what a query scores, in the order the index adds them up.
func (o oracle) terms(q asking) []term {
	var terms []term
	for _, w := range q.words {
		terms = append(terms, o.exact(w))
	}
	for _, s := range q.stems {
		if t, ok := o.stemmed(s, q.by[s]); ok {
			terms = append(terms, t)
		}
	}
	return terms
}

// search answers loose words and at most one phrase, in full.
func (o oracle) search(loose, phrase []string) []Hit {
	phrase = trimmed(phrase)
	q := read(loose, phrase)
	// The stop words of a phrase that was all stop words ask nothing.
	terms := o.terms(q)
	var hits []Hit
	for id, doc := range o {
		score := o.score(id, terms)
		if score > 0 && holds(doc, phrase) {
			h := Hit{ID: id, Score: score, Matched: q.matched(doc)}
			o.cover(&h, q)
			hits = append(hits, h)
		}
	}
	slices.SortFunc(hits, better)
	return hits
}

// cover reckons the share of the words asked that a document has, each
// counted by how rare it is, and notes which.
func (o oracle) cover(h *Hit, q asking) {
	sum, all := 0.0, 0.0
	for i, w := range q.words {
		c, have := o.ask(h.ID, w, q)
		rare := 1 + (float64(len(o))-have+0.5)/(have+0.5)
		sum += math.Log(rare) * c
		all += math.Log(rare)
		if c >= stemCover {
			h.Has |= 1 << i
		}
	}
	if all > 0 {
		h.Cover = sum / all
	}
}

// ask is how much of one word a document has, and in how many documents
// the word or a form of it is counted.
func (o oracle) ask(id int64, w string, q asking) (c, have float64) {
	s, stemmed := roots[w]
	have = o.exact(w).found
	if tally(o[id], func(d string) bool { return means(d, w) }) > 0 {
		c = 1
	}
	if !stemmed || !slices.Contains(q.by[s], w) {
		return c, have
	}
	if t, ok := o.stemmed(s, q.by[s]); ok {
		have = max(have, t.found)
		if c == 0 && t.count(o[id]) > 0 {
			c = stemCover
		}
	}
	return c, have
}

// words draws a few of the words from.
func words(t *rapid.T, label string, from []string, most int) []string {
	g := rapid.SliceOfN(rapid.SampledFrom(from), 0, most)
	return g.Draw(t, label)
}

// drawCorpus fills an index and the oracle alike, with ids that repeat.
func drawCorpus(t *rapid.T) (*Index, oracle) {
	x, o := New(), oracle{}
	for range rapid.IntRange(0, 30).Draw(t, "adds") {
		id := rapid.Int64Range(-3, 12).Draw(t, "id")
		doc := words(t, "doc", owned, 12)
		// A capital inside a sentence would mark a name, so lower them.
		x.Add(id, strings.ToLower(strings.Join(doc, " ")))
		o[id] = fields(doc)
	}
	return x, o
}

// TestAgainstOracle compares the index with brute force over random
// corpora and filters.
//
//	tests: Index.Search, Index.SearchIn
//	behaviour: scores, coverage and phrases are as brute force says
//	ft:id=search.oracle.against_oracle
//	ft:role=property
//	ft:inputs=seeded-rng
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestFilter
//	added: 2026-12-22
func TestAgainstOracle(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		x, o := drawCorpus(t)
		phrase := words(t, "phrase", plain, 3)
		loose := words(t, "loose", plain, 3)
		query := `"` + strings.Join(phrase, " ") + `" ` +
			strings.Join(loose, " ")
		limit := rapid.IntRange(1, 20).Draw(t, "limit")
		full := o.search(fields(loose), fields(phrase))
		mask := rapid.Uint16().Draw(t, "mask")
		agree(t, query, x.Search(query, limit), head(full, limit))
		filtered(t, x, query, limit, mask, full)
	})
}

// head is the first limit hits, or all of them.
func head(hits []Hit, limit int) []Hit {
	return hits[:min(limit, len(hits))]
}

// filtered checks a search that keeps the ids whose bit is in mask: the
// results, and exactly which ids were asked about, in order.
func filtered(
	t *rapid.T, x *Index, query string, limit int, mask uint16, full []Hit,
) {
	in := func(id int64) bool { return mask&(1<<(id+3)) != 0 }
	var want []Hit
	var reached []int64
	for _, h := range full {
		if len(want) == limit {
			break
		}
		reached = append(reached, h.ID)
		if in(h.ID) {
			want = append(want, h)
		}
	}
	keep, asked := recording(in)
	agree(t, query, x.SearchIn(query, limit, keep), want)
	if !slices.Equal(*asked, reached) {
		t.Fatalf("%q asked %v, want %v", query, *asked, reached)
	}
}

// agree compares with the oracle, allowing for rounding in the scores.
func agree(t *rapid.T, query string, got, want []Hit) {
	equal := slices.EqualFunc(got, want, func(a, z Hit) bool {
		return a.ID == z.ID && math.Abs(a.Score-z.Score) < 1e-9 &&
			math.Abs(a.Cover-z.Cover) < 1e-9 && a.Has == z.Has &&
			slices.Equal(a.Matched, z.Matched)
	})
	if !equal {
		t.Fatalf("%q gave %v, want %v", query, got, want)
	}
}

// pieces are the parts of compound text, chosen to collide often.
var pieces = []string{
	"go", "mod", "go.mod", "rc-v0.2.1", "v0.2.1", "--dry-run",
	"a/b.go:7", "maxLimit", "MaxLIMIT", "don't", "東京", "都",
	"https://x.io/a?b=c#d", "1f0c2e9a5b7d4c3e2f1a", "1f0c2e9", "…",
	"ada's", "Ada’S", "go.mod's", "ada", "1's", "v2", "'s",
	"the", "The", "of", "to", "--of", "running", "runs", "Running",
}

// drawText draws compound text, sometimes running pieces together.
func drawText(t *rapid.T, label string) string {
	piece := rapid.SampledFrom(pieces)
	glue := rapid.SampledFrom([]string{" ", " ", ".", "/", "-", ""})
	var text strings.Builder
	for range rapid.IntRange(0, 6).Draw(t, label) {
		text.WriteString(piece.Draw(t, label+" piece"))
		text.WriteString(glue.Draw(t, label+" glue"))
	}
	return text.String()
}

// TestCompoundText checks that a history of replacements
// changes nothing, and that a document holds its own text as a phrase.
//
//	tests: Index.Add, Index.Search, ranking.phraseIn
//	behaviour: replacing changes no answer to any query
//	ft:id=search.oracle.compound_text
//	ft:role=property
//	ft:inputs=seeded-rng
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAgainstOracle
//	added: 2026-12-22
func TestCompoundText(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		x, last := New(), map[int64]string{}
		for range rapid.IntRange(1, 20).Draw(t, "adds") {
			id := rapid.Int64Range(0, 6).Draw(t, "id")
			last[id] = drawText(t, "doc")
			x.Add(id, last[id])
		}
		fresh := New()
		for id, text := range last {
			fresh.Add(id, text)
		}
		query := drawText(t, "query")
		want := fresh.Search(query, 10)
		same(t, query, x.Search(query, 10), want)
		ownPhrase(t, x, last)
	})
}

// ownPhrase searches for each document by its whole text, quoted.
func ownPhrase(t *rapid.T, x *Index, docs map[int64]string) {
	for id, text := range docs {
		if terms, _ := termsOf(text); len(terms) == 0 {
			continue
		}
		hits := x.Search(`"`+text+`"`, len(docs))
		if !slices.ContainsFunc(hits, func(h Hit) bool {
			return h.ID == id
		}) {
			t.Fatalf("%q does not find itself: %v", text, hits)
		}
	}
}
