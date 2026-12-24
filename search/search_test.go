// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// filled is an index of the texts, numbered from one.
func filled(texts ...string) *Index {
	x := New()
	for i, text := range texts {
		x.Add(int64(i+1), text)
	}
	return x
}

// found lists the ids a query returns, best first.
func found(x *Index, query string) []int64 {
	var ids []int64
	for _, h := range x.Search(query, 100) {
		ids = append(ids, h.ID)
	}
	return ids
}

// TestWholeOutranksParts checks that an exact compound comes first, even
// against documents that repeat its parts.
//
//	tests: query.take, ranking.score
//	behaviour: a whole compound outranks its scattered parts
//	ft:id=search.search.whole_outranks_parts
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestLengthCounts
//	added: 2026-12-22
func TestWholeOutranksParts(t *testing.T) {
	x := filled(
		"go go go go and a mod, then go again",
		"we bumped go.mod for the release after a long talk about it",
		"mod the go, go the mod",
		"nothing to do with either",
		"go and see",
		"rc v0 is step 2 of 1 plan",
		"tagged rc-v0.2.1 today and pushed it",
	)
	if got := found(x, "go.mod"); len(got) != 4 || got[0] != 2 {
		t.Errorf("go.mod gave %v", got)
	}
	if got := found(x, "rc-v0.2.1"); len(got) == 0 || got[0] != 7 {
		t.Errorf("rc-v0.2.1 gave %v", got)
	}
}

// TestCompoundAddsNoLength checks that a compound and its words spelled
// apart weigh a document down equally.
//
//	tests: reading.take
//	behaviour: a compound adds nothing to a document's length
//	ft:id=search.search.compound_adds_no_length
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestCompoundAddsNoLength(t *testing.T) {
	x := filled("alpha beta/gamma", "alpha beta gamma")
	hits := x.Search("alpha", 2)
	if len(hits) != 2 || hits[0].Score != hits[1].Score {
		t.Errorf("hits = %+v", hits)
	}
}

// phraseCases map a query to the documents of phraseTexts it must find.
var phraseCases = map[string][]int64{
	`"quick brown fox"`:            {1},
	`"brown quick"`:                {2},
	`“quick brown”`:                {1},
	`"quick fox`:                   {1, 2},
	`"github actions"`:             {3, 4},
	`"GitHub actions"`:             {3, 4},
	`"run GitHub"`:                 {3, 4},
	`"go.mod file"`:                {5, 6},
	`"search/index.go"`:            {7},
	`"東京都"`:                        {8},
	`"quick brown" "lazy dog"`:     {1},
	`"quick brown" "missing word"`: nil,
	`""`:                           nil,
}

// phraseTexts are searched by phraseCases.
var phraseTexts = []string{
	"the quick brown fox jumps the lazy dog",
	"a brown, quick fox",
	"we run GitHub Actions nightly",
	"we run github actions nightly",
	"edit the go.mod file",
	"edit the go mod file",
	"open src/search/index.go now",
	"東京都に行く",
}

// TestPhrases checks that quoted words must be adjacent and in order.
//
//	tests: query.quoted, ranking.phraseIn
//	behaviour: quoted words are found adjacent and in order
//	ft:id=search.search.phrases
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestPhrases(t *testing.T) {
	x := filled(phraseTexts...)
	for query, want := range phraseCases {
		got := found(x, query)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s gave %v, want %v", query, got, want)
		}
	}
}

// TestLongPhrase checks that a long repetitive phrase is followed without
// decoding its places again at each step, as pasted logs would need. Doing
// that allocates gigabytes here.
//
//	tests: ranking.places
//	behaviour: a long phrase decodes each list once
//	ft:id=search.search.long_phrase
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestPhrases
//	added: 2026-12-22
func TestLongPhrase(t *testing.T) {
	text := strings.Repeat("q.", 20000)
	x := filled(text)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if got := found(x, `"`+text+`"`); len(got) != 1 {
		t.Errorf("gave %v", got)
	}
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; used > 1<<26 {
		t.Errorf("allocated %d bytes", used)
	}
}

// TestLengthCounts checks that more words do weigh a document down, so
// that equal scores for compounds mean something.
//
//	tests: ranking.score
//	behaviour: more words do weigh a document down
//	anti-test of: TestCompoundAddsNoLength
//	ft:id=search.search.length_counts
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestLengthCounts(t *testing.T) {
	hits := filled("alpha beta", "alpha beta gamma delta").Search("alpha", 2)
	if len(hits) != 2 || hits[0].ID != 1 || hits[0].Score <= hits[1].Score {
		t.Errorf("hits = %+v", hits)
	}
}

// TestMatched checks the terms reported: query order, once each.
//
//	tests: ranking.matched
//	behaviour: matched terms come in query order, once each
//	ft:id=search.search.matched
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestMatched(t *testing.T) {
	x := filled("zeta alpha go.mod")
	for query, want := range map[string][]string{
		"zeta nope alpha zeta": {"zeta", "alpha"},
		"GO.MOD alpha":         {"go.mod", "go", "mod", "alpha"},
	} {
		hits := x.Search(query, 1)
		if len(hits) != 1 || !slices.Equal(hits[0].Matched, want) {
			t.Errorf("%q matched %+v, want %v", query, hits, want)
		}
	}
}

// TestNothing checks the searches that must come back empty.
//
//	tests: Index.Search
//	behaviour: empty, unknown and unlimited queries find nothing
//	ft:id=search.search.nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestNothing(t *testing.T) {
	x := filled("alpha", "alpha")
	for _, query := range []string{"", "  ", "!?", "unknown", `"`} {
		if got := x.Search(query, 10); len(got) != 0 {
			t.Errorf("%q gave %v", query, got)
		}
	}
	for _, limit := range []int{0, -1} {
		if got := x.Search("alpha", limit); len(got) != 0 {
			t.Errorf("limit %d gave %v", limit, got)
		}
	}
	if got := New().Search("alpha", 10); len(got) != 0 {
		t.Errorf("empty index gave %v", got)
	}
}

// TestTies checks that equal scores go by id, at any limit.
//
//	tests: better, ranking.trim
//	behaviour: equal scores are ordered by id at any limit
//	ft:id=search.search.ties
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestLengthCounts
//	added: 2026-12-22
func TestTies(t *testing.T) {
	x := New()
	for _, id := range []int64{9, -3, 7, 1, 8, 2, 6} {
		x.Add(id, "same words here")
	}
	want := []int64{-3, 1, 2, 6, 7, 8, 9}
	for limit := 1; limit <= len(want); limit++ {
		var got []int64
		for _, h := range x.Search("words", limit) {
			got = append(got, h.ID)
		}
		if !slices.Equal(got, want[:limit]) {
			t.Errorf("limit %d gave %v", limit, got)
		}
	}
}

// TestReplace checks that adding an id again forgets the old text.
//
//	tests: Index.Add
//	behaviour: adding an id again forgets the old text
//	ft:id=search.search.replace
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestCompaction
//	added: 2026-12-22
func TestReplace(t *testing.T) {
	x := filled("old words", "other")
	x.Add(1, "new text")
	if got := found(x, "old"); got != nil {
		t.Errorf("old gave %v", got)
	}
	if got := found(x, "new"); !slices.Equal(got, []int64{1}) {
		t.Errorf("new gave %v", got)
	}
	x.Add(1, "")
	if got := found(x, "new text words"); got != nil {
		t.Errorf("emptied document gave %v", got)
	}
}

// revised is the text of a document at one of its revisions.
func revised(i int) string {
	return fmt.Sprintf("common w%d x%d dir/f%d.go", i%7, i%501, i%13)
}

// TestCompaction replaces documents often enough to force rebuilds, and
// compares the result with an index that only saw the final texts.
//
//	tests: Index.compactIfStale
//	behaviour: rebuilt lists answer as a fresh index does
//	ft:id=search.search.compaction
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestReplace
//	added: 2026-12-22
func TestCompaction(t *testing.T) {
	const ids, adds = 100, 5 * compactAt
	x, last := New(), map[int64]string{}
	for i := range adds {
		id := int64(i*31%ids + 1)
		last[id] = revised(i)
		x.Add(id, last[id])
	}
	if len(x.docs) > ids+compactAt {
		t.Errorf("%d documents held for %d ids", len(x.docs), ids)
	}
	fresh := New()
	for id, text := range last {
		fresh.Add(id, text)
	}
	for _, q := range []string{"common", "w3 x9", "f4.go", `"dir f4"`} {
		same(t, q, x.Search(q, 20), fresh.Search(q, 20))
	}
}

// reporter is what a test and a property both offer.
type reporter interface {
	// Helper marks the caller as a helper.
	Helper()
	// Errorf records a failure.
	Errorf(string, ...any)
}

// same reports a difference between two results.
func same(t reporter, query string, got, want []Hit) {
	t.Helper()
	equal := slices.EqualFunc(got, want, func(a, b Hit) bool {
		return a.ID == b.ID && a.Score == b.Score && a.Cover == b.Cover &&
			a.Has == b.Has && slices.Equal(a.Matched, b.Matched)
	})
	if !equal {
		t.Errorf("%q gave %v, want %v", query, got, want)
	}
}

// TestConcurrent searches and saves while one goroutine adds. It is for
// the race detector, and checks that results are always sound.
//
//	tests: Index.Add, Index.SearchIn, Index.Save
//	behaviour: searches and saves stay sound during adds
//	ft:id=search.search.concurrent
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=race-safe
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestConcurrent(t *testing.T) {
	x := filled("common start")
	var readers sync.WaitGroup
	done := make(chan struct{})
	for range 4 {
		readers.Go(func() { searchUntil(t, x, done) })
	}
	for i := range 3 * compactAt {
		x.Add(int64(i%200), revised(i))
	}
	close(done)
	readers.Wait()
}

// searchUntil queries until done is closed.
func searchUntil(t *testing.T, x *Index, done chan struct{}) {
	for {
		for _, h := range x.Search(`common "dir f4" w1`, 10) {
			if h.Score <= 0 || len(h.Matched) == 0 {
				t.Errorf("unsound hit %+v", h)
			}
		}
		x.SearchIn("common", 3, func(id int64) bool { return id <= x.Last() })
		select {
		case <-done:
			return
		default:
		}
	}
}
