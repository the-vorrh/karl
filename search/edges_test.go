// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"slices"
	"testing"
)

// TestHeldGrowsWithWhatIsAdded adds texts, which a follower writes out when
// they are held to take so much.
//
//	tests: Index.Held, Index.Add
//	behaviour: what an index says it holds grows with what is added to it
//	ft:id=karl.search.index.held
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-23
func TestHeldGrowsWithWhatIsAdded(t *testing.T) {
	t.Parallel()
	x := New()
	if x.Held() != 0 {
		t.Fatal("an empty index holds", x.Held())
	}
	x.Add(1, "amber heron")
	one := x.Held()
	x.Add(2, "amber heron")
	again := x.Held()
	x.Add(3, "a wholly other set of words")
	if one <= 0 || again < one || x.Held()-again <= again-one {
		t.Error("held", one, again, x.Held())
	}
}

// TestListCutAnywhere cuts a list at every length and walks what is left.
//
//	tests: cursor.next, occurrenceBytes
//	behaviour: a cut list gives the entries it has whole, and says it is cut
//	ft:id=karl.search.postings.cut
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestListCutAnywhere(t *testing.T) {
	t.Parallel()
	var p postings
	// Once and often, near and far, and a width of more than one word.
	p.add(3, []occurrence{{at: 0, width: 1}})
	p.add(500, []occurrence{{at: 1, width: 3}, {at: 900, width: 200}})
	p.add(100_000, []occurrence{{at: 70_000, width: 1}})
	var ends []int
	var docs []uint64
	for c := (cursor{rest: p.buf}); c.next(); {
		ends = append(ends, len(p.buf)-len(c.rest))
		docs = append(docs, c.doc)
	}
	for n := range len(p.buf) + 1 {
		var got []uint64
		c := cursor{rest: p.buf[:n:n]}
		for c.next() {
			got = append(got, c.doc)
		}
		whole, at := slices.BinarySearch(ends, n)
		if at {
			whole++
		}
		if !slices.Equal(got, docs[:whole]) || c.bad == (at || n == 0) {
			t.Errorf("cut at %d: %v, cut %v", n, got, c.bad)
		}
	}
}

// TestAWordOfTwoStemsIsSaidOnce asks words whose stems are a chain, so
// that one word of a document answers both.
//
//	tests: Index.Search, ranking.matched, appendOnce
//	behaviour: a word a document holds is named once however it was asked
//	ft:id=karl.search.streams.once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestAWordOfTwoStemsIsSaidOnce(t *testing.T) {
	t.Parallel()
	// "abased" stems to "abas", which stems to "aba".
	x := filled("abas abased")
	got := x.Search("abased aba", 1)
	if len(got) != 1 {
		t.Fatal(got)
	}
	said := slices.Clone(got[0].Matched)
	slices.Sort(said)
	if len(said) != len(slices.Compact(said)) ||
		!slices.Contains(got[0].Matched, "abas") {
		t.Errorf("says %q", got[0].Matched)
	}
}

// TestAPartOfOnlyMarks indexes a path with a step that holds no word.
//
//	tests: compoundGroup, builder.add
//	behaviour: a step of only marks is passed over, the rest still found
//	ft:id=karl.search.words.marks
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestAPartOfOnlyMarks(t *testing.T) {
	t.Parallel()
	x := filled("see made/_/up.go now", "made of nothing")
	// The whole path ranks its own text first, and a lone mark is no word.
	for query, want := range map[string][]int64{
		"made/_/up.go": {1, 2}, "up.go": {1}, "nothing": {2}, "_": nil,
	} {
		var got []int64
		for _, hit := range x.Search(query, 5) {
			got = append(got, hit.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q finds %v", query, got)
		}
	}
}
