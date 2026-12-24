package search

import "strings"

const (
	// partShare is the weight that the parts of one compound split between
	// them. Under one, so that a compound found whole counts for more than
	// its pieces found scattered.
	partShare = 0.5
	// stemShare is what a match by stem counts, against the word as asked.
	// The exact word matches by stem as well, so it always gets both.
	stemShare = 0.5
)

// skipped stands, among a phrase run's words, for a stop word.
const skipped = -2

// curly turns typographic double quotes into the plain one.
var curly = strings.NewReplacer("“", `"`, "”", `"`, "„", `"`)

// unit is one run of a quoted phrase, as indexes into the query's terms.
type unit struct {
	// gap is how many words may be anything, for a run that is only stop
	// words, or zero for a run that must be found.
	gap uint64
	// whole is the run as one term, or -1.
	whole int
	// words are the run's words, which may stand in for the whole. There
	// are none when the whole is itself the one word.
	words []int
}

// sought is a stem to look for.
type sought struct {
	// stem is the stem.
	stem string
	// weight is how much it counts.
	weight float64
	// other says a word asked for is not spelled as the stem.
	other bool
}

// query is a parsed query.
type query struct {
	// terms are the distinct terms, in the order asked.
	terms []string
	// weights holds how much each term counts.
	weights []float64
	// index finds a term in terms.
	index map[string]int
	// stems are the stems of the loose words, each once.
	stems []sought
	// phrases must each be found in a document for it to count.
	phrases [][]unit
	// asks are what the query asks for, to count coverage over.
	asks []ask
}

// parse reads a query. Text after an odd last quote is ordinary.
func parse(text string) query {
	q := query{index: map[string]int{}}
	parts := strings.Split(curly.Replace(text), `"`)
	lone := runs(text) == 1
	for i, part := range parts {
		if i%2 == 1 && i < len(parts)-1 {
			q.quoted(part, lone)
			continue
		}
		scan(part, func(g group) {
			g.shown = g.shown || lone && g.capital
			q.take(g)
			q.seek(g)
			q.seekAsk(g, true)
		})
	}
	return q
}

// runs counts the runs of a query. One on its own is no sentence, so any
// capital it has was meant.
func runs(text string) int {
	n := 0
	scan(text, func(group) { n++ })
	return n
}

// quoted reads a phrase. Its words are looked for as written, so it adds
// no stems.
func (q *query) quoted(part string, lone bool) {
	var phrase []unit
	scan(part, func(g group) {
		g.shown = g.shown || lone && g.capital
		q.take(g)
		phrase = append(phrase, q.unit(g))
		q.seekAsk(g, false)
	})
	// A stop word at either end asks nothing of a document.
	for len(phrase) > 0 && phrase[0].gap > 0 {
		phrase = phrase[1:]
	}
	for len(phrase) > 0 && phrase[len(phrase)-1].gap > 0 {
		phrase = phrase[:len(phrase)-1]
	}
	if len(phrase) > 0 {
		q.phrases = append(q.phrases, phrase)
	}
}

// take adds the terms of one run: those that stand for it in full, and
// the rest sharing a smaller weight. A stop word adds nothing.
func (q *query) take(g group) {
	if g.stopped() && !g.shown {
		return
	}
	seen := map[string]bool{}
	for _, term := range g.main {
		seen[term] = true
		q.want(term, 1)
	}
	// A possessive counts in its own right without the s, and not as one
	// part among many.
	stem, found := strings.CutSuffix(g.whole, "'s")
	if found && (!isStop(stem) || g.shown) {
		seen[stem] = true
		q.want(stem, partShare)
	}
	parts := rest(g, seen)
	weight := 1.0
	if len(g.main) > 0 {
		weight = partShare / float64(max(len(parts), 1))
	}
	for _, term := range parts {
		q.want(term, weight)
	}
}

// rest lists the run's other terms, once each: compounds, then words.
func rest(g group, seen map[string]bool) []string {
	var parts []string
	add := func(term string) {
		if !seen[term] && !isStop(term) {
			seen[term] = true
			parts = append(parts, term)
		}
	}
	for _, j := range g.joins {
		add(j.term)
	}
	for _, w := range g.words {
		add(w)
	}
	return parts
}

// seek notes the stem of a loose word. A query is rarely a sentence, so a
// capital in it says nothing about names.
func (q *query) seek(g group) {
	s, ok := g.stem()
	if !ok {
		return
	}
	weight := stemShare * q.weights[q.index[g.whole]]
	for i := range q.stems {
		if have := &q.stems[i]; have.stem == s {
			have.weight = max(have.weight, weight)
			have.other = have.other || s != g.whole
			return
		}
	}
	q.stems = append(q.stems, sought{s, weight, s != g.whole})
}

// want notes a term, keeping the greatest weight it was asked with.
func (q *query) want(term string, weight float64) {
	i, found := q.index[term]
	if !found {
		q.index[term] = len(q.terms)
		q.terms = append(q.terms, term)
		q.weights = append(q.weights, weight)
		return
	}
	q.weights[i] = max(q.weights[i], weight)
}

// unit finds the terms of a run that has been taken.
func (q *query) unit(g group) unit {
	if g.stopped() && !g.shown {
		return unit{whole: -1, gap: 1}
	}
	u := unit{whole: -1}
	if i, found := q.index[g.whole]; found {
		u.whole = i
	}
	if g.plain() {
		return u
	}
	telling := false
	for _, w := range g.words {
		i, found := q.index[w]
		if !found {
			i = skipped
		}
		telling = telling || found
		u.words = append(u.words, i)
	}
	switch {
	case telling:
	case g.whole == "":
		// Too long to keep whole, so only its length can be asked for.
		return unit{whole: -1, gap: uint64(len(u.words))}
	default:
		// Words that are all stop words would match anything at all.
		u.words = nil
	}
	return u
}
