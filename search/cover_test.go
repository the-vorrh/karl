// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"math"
	"slices"
	"testing"
)

// covering is what one document has of a query.
type covering struct {
	// query is asked.
	query string
	// doc is the text.
	doc string
	// has lists the asks it has.
	has []string
}

// coverings are the ways a document can have what is asked.
var coverings = []covering{
	{"running tasks", "running tasks", []string{"running", "tasks"}},
	{"running tasks", "runs a task", []string{"running", "tasks"}},
	{"running tasks", "tasks only", []string{"tasks"}},
	{"go.mod", "edit go.mod", []string{"go.mod"}},
	{"go.mod", "go and mod", nil},
	{"ada's owl", "ada owl", []string{"ada's", "owl"}},
	{"ada owl", "ada's owl", []string{"ada", "owl"}},
	{"the owl the owl", "owl", []string{"owl"}},
	{`"barn owl" hoot`, "a barn owl", []string{"barn", "owl"}},
	{`"running"`, "running", []string{"running"}},
	{"東京", "東京に", []string{"東京"}},
}

// TestCovering checks which of the asks each document has.
//
//	tests: Asks, ranking.planAsks, plan.covered
//	behaviour: a hit says which asks it has, as written or by stem
//	ft:id=search.cover.covering
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestCovering(t *testing.T) {
	for _, c := range coverings {
		asks := Asks(c.query)
		hits := filled(c.doc).Search(c.query, 1)
		if len(hits) != 1 {
			t.Fatalf("%q: %q is not found", c.query, c.doc)
		}
		var has []string
		for i, ask := range asks {
			if hits[0].Has&(1<<i) != 0 {
				has = append(has, ask)
			}
		}
		if !slices.Equal(has, c.has) {
			t.Errorf("%q: %q has %v, want %v", c.query, c.doc, has, c.has)
		}
		if whole := len(c.has) == len(asks); All(hits[0].Has,
			len(asks)) != whole {
			t.Errorf("%q: %q all %v", c.query, c.doc, !whole)
		}
	}
}

// shares is what each document of rarity covers of "common rare".
func shares(t *testing.T, docs ...string) []float64 {
	got := make([]float64, len(docs))
	for _, h := range filled(docs...).Search("common rare running", 99) {
		got[h.ID-1] = h.Cover
	}
	return got
}

// TestRarity checks that the rare thing counts for more of the share than
// the common one, a stem for a little less than the word, and all for one.
//
//	tests: ranking.rarity, ranking.cover
//	behaviour: rarer asks are a bigger share, and a stem a smaller one
//	ft:id=search.cover.rarity
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestCovering
//	added: 2026-12-22
func TestRarity(t *testing.T) {
	got := shares(t, "common", "rare", "common rare running",
		"common rare runs", "common", "common")
	if got[1] <= got[0] || math.Abs(got[2]-1) > 1e-12 {
		t.Errorf("shares %v", got)
	}
	if got[3] >= got[2] || got[3] < stemCover {
		t.Errorf("a stem covers %v of what the word does %v", got[3], got[2])
	}
}
