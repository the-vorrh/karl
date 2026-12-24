// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

// TestWhatAQueryWeighs reads queries and holds each term to its weight: what
// stands for a run counts in full, and its parts share a smaller weight.
//
//	tests: parse, query.take, pairGroup
//	behaviour: each term of a query weighs what its place in it says
//	anti-test of: TestWholeOutranksParts
//	ft:id=karl.search.query.weights
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatAQueryWeighs(t *testing.T) {
	t.Parallel()
	sixth := partShare / 3
	for text, want := range map[string]map[string]float64{
		// A possessive counts in its own right without the s.
		"go.mod's": {"go.mod's": 1, "go.mod": partShare, "go": sixth,
			"mod": sixth, "mod's": sixth},
		// A lone part has the parts' share to itself.
		"#12": {"#12": 1, "12": partShare},
		// Unspaced writing is asked for by its pairs, and by its
		// characters when there is only one.
		"東京": {"東京": 1, "東": partShare / 2, "京": partShare / 2},
		"東":  {"東": 1},
		// A run too long to keep whole leaves its words in full.
		strings.Repeat("abc/", maxJoin/4+1): {"abc": 1},
	} {
		q := parse(text)
		got := map[string]float64{}
		for i, term := range q.terms {
			got[term] = q.weights[i]
		}
		if !maps.Equal(got, want) {
			t.Errorf("%.20q weighs %v", text, got)
		}
	}
	// Two words of one stem seek it once, whichever comes first.
	for _, text := range []string{"deploy deploys", "deploys deploy"} {
		q := parse(text)
		want := sought{"deploy", stemShare, true}
		if len(q.stems) != 1 || q.stems[0] != want {
			t.Errorf("%q seeks %+v", text, q.stems)
		}
	}
}

// rare is how much a term in have of count documents is worth.
func rare(have, count float64) float64 {
	return math.Log(1 + (count-have+0.5)/(have+0.5))
}

// cover is a share of a query and which of its asks are had.
type cover struct {
	share float64
	has   uint64
}

// covers searches texts and gives what each hit covers, by its place.
func covers(query string, texts ...string) map[int64]cover {
	got := map[int64]cover{}
	for _, h := range filled(texts...).Search(query, len(texts)) {
		got[h.ID] = cover{math.Round(h.Cover*1e9) / 1e9, h.Has}
	}
	return got
}

// TestHowMuchIsCovered holds what hits cover to sums made by hand.
//
//	tests: query.newAsk, ranking.planAsks, ranking.rarity, plan.covered
//	behaviour: a hit covers each ask it has by how rare the ask is
//	anti-test of: TestCovering
//	ft:id=karl.search.cover.sums
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestHowMuchIsCovered(t *testing.T) {
	t.Parallel()
	// share is some of two weights over both, rounded as covers does.
	share := func(had, a, b float64) float64 {
		return math.Round(had/(a+b)*1e9) / 1e9
	}
	// No document has go.mod whole, so it is as rare as the first of
	// its words, in two of six, and having its words is half of it.
	mod, alpha := rare(2, 6), rare(3, 6)
	check := func(query string, want map[int64]cover, texts ...string) {
		t.Helper()
		if got := covers(query, texts...); !maps.Equal(got, want) {
			t.Errorf("%q covers %v, not %v", query, got, want)
		}
	}
	check("go.mod alpha", map[int64]cover{
		1: {share(alpha, mod, alpha), 2},
		2: {share(alpha, mod, alpha), 2},
		3: {share(mod/2, mod, alpha), 0},
		4: {share(mod/4, mod, alpha), 0},
		5: {share(mod/4, mod, alpha), 0},
		6: {share(mod/4+alpha, mod, alpha), 2},
	}, "alpha", "alpha", "go mod", "go gone", "mod", "mod alpha")
	// A possessive with no stem is met by the word without it, even
	// the query's first.
	check("v2 v2's", map[int64]cover{1: {0.95, 3}}, "v2", "bo")
	// One whose word was not sought is met by nothing else.
	check("zebra will's", map[int64]cover{
		1: {share(rare(1, 2), rare(1, 2), rare(0, 2)), 1},
	}, "zebra", "bo")
	// An unspaced run is had by its pairs, not by its characters
	// apart, and in full is no more than all of it.
	tokyo, owl := rare(1, 3), rare(2, 3)
	check("東京 owl", map[int64]cover{
		1: {1, 3},
		2: {share(owl, tokyo, owl), 2},
	}, "東京 owl", "東 owl 京", "bo")
	// A character on its own is all its run has to be had by.
	check("東 owl", map[int64]cover{1: {1, 3}}, "東 owl", "bo")
}

// TestPastTheAsksToldApart asks for more things than have a bit each.
//
//	tests: Asks, All, ranking.cover
//	behaviour: all the asks told apart are had by what has every one
//	anti-test of: TestCovering
//	ft:id=karl.search.cover.many
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPastTheAsksToldApart(t *testing.T) {
	t.Parallel()
	var words []string
	for i := range asksMost + 6 {
		words = append(words, fmt.Sprintf("w%02d", i))
	}
	text := strings.Join(words, " ")
	asks := Asks(text)
	hits := filled(text).Search(text, 1)
	if len(asks) != 64 || len(hits) != 1 || hits[0].Has != math.MaxUint64 ||
		!All(hits[0].Has, len(words)) || All(hits[0].Has>>1, len(words)) {
		t.Error(len(asks), hits)
	}
}

// TestAPhraseIsItsWords asks for quoted words, which are had only as they
// were quoted.
//
//	tests: ranking.phraseIn, ranking.wordsAt, query.quoted, appendSpans
//	behaviour: a phrase is found where its words stand so, and nowhere else
//	anti-test of: TestPartsAsOne
//	ft:id=karl.search.phrase.words
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAPhraseIsItsWords(t *testing.T) {
	t.Parallel()
	x := filled("of go now", "go alone", "cat dog here", "dog then cat",
		"cat and dog", "IT desk", "a cat",
		"parseHTTPRequestNow done")
	for query, want := range map[string][]int64{
		// The stop word holds its place, and there must be one.
		`"of.go"`: {1},
		// What covers four words is followed by what follows them all.
		`"parsehttprequestnow done"`: {8},
		// Both words, one after the other.
		`"cat.dog"`: {3},
		// Quoted stop words alone ask nothing, unless meant.
		`"the" cat`: {3, 4, 5, 7},
		`"it"`:      nil,
		`"It"`:      {6},
	} {
		got := found(x, query)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%q finds %v", query, got)
		}
	}
}

// TestTheDeadStayGone kills documents at the places where one word of marks
// ends and the next begins, in a part and in memory.
//
//	tests: Part.Without, Part.Dead, still.mark, still.doc
//	behaviour: just those that died are passed over, wherever they are
//	anti-test of: TestHeldStands
//	ft:id=karl.search.parts.dead
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestTheDeadStayGone(t *testing.T) {
	t.Parallel()
	const count = 192
	x := New()
	for id := range int64(count) {
		x.Add(id, "owl")
	}
	whole := segmented(t, x)
	dead := []int{0, 63, 64, 65, 127, 128, 129, 191}
	less := whole.Without(dead...)
	var want []int64
	for n := range count {
		gone := slices.Contains(dead, n)
		if less.Dead(n) != gone || whole.Dead(n) {
			t.Fatal("dead at", n)
		}
		if !gone {
			want = append(want, int64(n))
		}
	}
	hits, err := Across(nil, []*Part{less}, "owl", count)
	var got []int64
	for _, h := range hits {
		got = append(got, h.ID)
	}
	slices.Sort(got)
	if err != nil || !slices.Equal(got, want) || less.Live() != len(want) {
		t.Error(err, less.Live(), got)
	}
	// In memory the same, each replaced by words not asked for. One is
	// replaced twice, so that a mark is needed past the last word of
	// them that a shorter list would have.
	for _, n := range dead {
		x.Add(int64(n), "bat")
	}
	holds := func(x *Index, want []int64) {
		t.Helper()
		var got []int64
		err := Hold(x, "owl").Each(nil, func(m *Match) {
			got = append(got, m.ID)
		})
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Error(err, "held", got)
		}
	}
	holds(x, want)
	again := New()
	for id := range int64(count) {
		again.Add(id, "owl")
	}
	again.Add(0, "owl")
	again.Add(0, "bat")
	var rest []int64
	for id := range int64(count - 1) {
		rest = append(rest, id+1)
	}
	holds(again, rest)
}

// TestCompactedWhenMostIsDead replaces documents up to where the lists are
// written again, and one more.
//
//	tests: Index.compactIfStale, Index.dead
//	behaviour: the lists are written again once enough of them, and more
//	than the live, are dead, and not before
//	anti-test of: TestHeldGrowsWithWhatIsAdded
//	ft:id=karl.search.index.compacted
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCompactedWhenMostIsDead(t *testing.T) {
	t.Parallel()
	// One document replaced: enough dead is what tells.
	x := New()
	for range compactAt {
		x.Add(1, "owl")
	}
	if len(x.docs) != compactAt || x.dead() != compactAt-1 {
		t.Fatal("before it was due:", len(x.docs), x.dead())
	}
	x.Add(1, "owl")
	if len(x.docs) != 1 || x.dead() != 0 {
		t.Fatal("when it was due:", len(x.docs), x.dead())
	}
	// Many live: more dead than live is what tells.
	const live = compactAt + 1
	x = New()
	for id := range int64(live) {
		word := "old"
		if id == 7 {
			word = "old heron"
		}
		x.Add(id, word)
	}
	if x.dead() != 0 {
		t.Fatal("dead with none replaced:", x.dead())
	}
	for id := range int64(live) {
		word := "owl"
		if id == 7 {
			word = "owl heron"
		}
		x.Add(id, word)
	}
	if len(x.docs) != 2*live {
		t.Fatal("as many dead as live:", len(x.docs))
	}
	x.Add(0, "owl")
	if len(x.docs) != live || x.terms["old"] != nil ||
		len(x.Search("owl", 2*live)) != live ||
		!slices.Equal(found(x, "heron"), []int64{7}) {
		t.Error("when more were dead:", len(x.docs), found(x, "heron"))
	}
}
