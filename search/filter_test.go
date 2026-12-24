// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// possessiveCases map a query to the documents of possessiveTexts it
// must find.
var possessiveCases = map[string][]int64{
	"ada":           {1, 2, 3},
	"ADA’S":         {1, 2, 3},
	`"ada"`:         {1, 2, 3},
	`"ada's"`:       {2, 3},
	`"ada notes"`:   {1, 2, 3},
	`"ada's notes"`: {2, 3},
	"go.mod":        {4},
	`"go.mod"`:      {4},
	"it":            nil,
	"don":           nil,
}

// possessiveTexts are searched by possessiveCases.
var possessiveTexts = []string{
	"ada notes", "ada's notes", "Ada’s notes", "go.mod's owner", "it's don't",
}

// TestPossessive checks that a name and its possessive find each other.
//
//	tests: builder.possessives, Index.Search
//	behaviour: a name and its possessive find each other
//	ft:id=search.filter.possessive
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestPossessive(t *testing.T) {
	x := filled(possessiveTexts...)
	for query, want := range possessiveCases {
		got := found(x, query)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s gave %v, want %v", query, got, want)
		}
	}
}

// TestPossessiveRank checks that the form asked for comes first, and
// that the extra term makes no document longer.
//
//	tests: query.take, ranking.score
//	behaviour: the form asked for comes first and adds no length
//	ft:id=search.filter.possessive_rank
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPossessive
//	added: 2026-12-22
func TestPossessiveRank(t *testing.T) {
	x := filled("ada notes", "ada's notes")
	if got := found(x, "ada's"); !slices.Equal(got, []int64{2, 1}) {
		t.Errorf("ada's gave %v", got)
	}
	for _, query := range []string{"ada", "notes"} {
		hits := x.Search(query, 2)
		if len(hits) != 2 || hits[0].Score != hits[1].Score {
			t.Errorf("%s gave %+v", query, hits)
		}
	}
	// A compound asked for in the possessive still beats its parts.
	x = filled("go go go go mod mod mod mod", "edit go.mod now",
		"other", "words", "here")
	if got := found(x, "go.mod's"); !slices.Equal(got, []int64{2, 1}) {
		t.Errorf("go.mod's gave %v", got)
	}
}

// numbered is an index where lower ids rank higher.
func numbered(n int) *Index {
	x := New()
	for i := range n {
		x.Add(int64(i+1), "word"+strings.Repeat(" filler", i))
	}
	return x
}

// recording is a filter that accepts what want does and records each call.
func recording(want func(int64) bool) (func(int64) bool, *[]int64) {
	var asked []int64
	return func(id int64) bool {
		asked = append(asked, id)
		return want(id)
	}, &asked
}

// ids lists the documents of hits.
func ids(hits []Hit) []int64 {
	var out []int64
	for _, h := range hits {
		out = append(out, h.ID)
	}
	return out
}

// filterCase is a limit, and what an even filter gives and asks over ten
// documents.
type filterCase struct {
	// limit is the number wanted.
	limit int
	// got are the ids returned.
	got []int64
	// asked is how far down the filter should be consulted.
	asked int
}

// filterCases cover a limit met early, exactly at the end, and never.
var filterCases = []filterCase{
	{-1, nil, 0},
	{0, nil, 0},
	{1, []int64{2}, 2},
	{3, []int64{2, 4, 6}, 6},
	{5, []int64{2, 4, 6, 8, 10}, 10},
	{50, []int64{2, 4, 6, 8, 10}, 10},
}

// TestFilter checks the results, and that no document is asked about
// that could not be reached, nor any twice.
//
//	tests: Index.SearchIn, ranking.choose
//	behaviour: a filter gets the best it accepts and is asked no more
//	ft:id=search.filter.filter
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestFilter(t *testing.T) {
	x := numbered(10)
	all := ids(x.Search("word", 10))
	for _, c := range filterCases {
		keep, asked := recording(func(id int64) bool { return id%2 == 0 })
		got := ids(x.SearchIn("word", c.limit, keep))
		if !slices.Equal(got, c.got) || !slices.Equal(*asked, all[:c.asked]) {
			t.Errorf("limit %d gave %v asking %v", c.limit, got, *asked)
		}
	}
}

// TestFilterScores checks that a filter changes no score, and that a nil
// one is no filter.
//
//	tests: Index.SearchIn
//	behaviour: a filter changes no score and nil is no filter
//	ft:id=search.filter.filter_scores
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestFilterPhrase
//	added: 2026-12-22
func TestFilterScores(t *testing.T) {
	x := numbered(6)
	whole := x.Search("word filler", 6)
	same(t, "nil", x.SearchIn("word filler", 6, nil), whole)
	last := x.SearchIn("word filler", 6, func(id int64) bool {
		return id == whole[5].ID
	})
	same(t, "one", last, whole[5:])
	if got := x.SearchIn("word", 6, func(int64) bool { return false }); got !=
		nil {
		t.Errorf("nothing kept gave %v", got)
	}
}

// TestFilterPhrase checks that a document failing a phrase is not asked.
//
//	tests: Index.SearchIn, ranking.phrasesIn
//	behaviour: a document failing a phrase is never asked about
//	anti-test of: TestFilter
//	ft:id=search.filter.filter_phrase
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestFilterPhrase(t *testing.T) {
	x := filled("red fish", "fish red", "red fish")
	keep, asked := recording(func(int64) bool { return true })
	x.SearchIn(`"red fish"`, 10, keep)
	if !slices.Equal(*asked, []int64{1, 3}) {
		t.Errorf("asked %v", *asked)
	}
}

// TestFilterUsesIndex checks that a filter may add and search without
// deadlock, and that what it adds is not in this search's results.
//
//	tests: Index.SearchIn
//	behaviour: a filter may add and search without deadlock
//	ft:id=search.filter.filter_uses_index
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestFilterUsesIndex(t *testing.T) {
	x := numbered(5)
	got := ids(x.SearchIn("word", 10, func(id int64) bool {
		x.Add(id+100, "word")
		x.Add(id, "replaced")
		return len(x.Search("word", 1)) == 1 && x.Last() == id+100
	}))
	if !slices.Equal(got, []int64{1, 2, 3, 4, 5}) {
		t.Errorf("gave %v", got)
	}
}

// TestManyTerms checks what is reported as matched when the query has
// more terms than one word of bits holds.
//
//	tests: ranking.gather, ranking.hit
//	behaviour: matched terms are right past one word of bits
//	ft:id=search.filter.many_terms
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestFilterPhrase
//	added: 2026-12-22
func TestManyTerms(t *testing.T) {
	var query []string
	for i := range 150 {
		query = append(query, "t"+strconv.Itoa(i))
	}
	x := filled("t0 t63 t64", "t127 t128 t149", "t5")
	all := strings.Join(query, " ")
	got := x.SearchIn(all, 3, func(int64) bool { return true })
	same(t, "many", got, x.Search(all, 3))
	if len(got) != 3 || len(got[0].Matched)+len(got[1].Matched) != 6 {
		t.Errorf("gave %+v", got)
	}
}

// lastSteps are ids added in turn, and the highest after each.
var lastSteps = [][2]int64{{-9, -9}, {-9, -9}, {-20, -9}, {5, 5}, {3, 5},
	{5, 5}, {0, 5}}

// TestLast checks the highest id.
//
//	tests: Index.Last
//	behaviour: the highest id is kept
//	ft:id=search.filter.last
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestLast(t *testing.T) {
	x := New()
	if x.Last() != 0 {
		t.Error("an empty index has a last id")
	}
	for _, step := range lastSteps {
		x.Add(step[0], "")
		if x.Last() != step[1] {
			t.Errorf("after %d last is %d", step[0], x.Last())
		}
	}
}
