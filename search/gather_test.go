// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// allAtOnce adds a text as it was added before long ones were gathered in
// parts: every place held, then each term's listed.
func allAtOnce(x *Index, id int64, text string) {
	found, words := occurrences(text)
	x.mu.Lock()
	defer x.mu.Unlock()
	x.retire(id)
	number := uint32(len(x.docs))
	x.hold(document{id: id, words: words})
	for len(found) > 0 {
		n := 1
		for n < len(found) && found[n].term == found[0].term {
			n++
		}
		p := x.list(found[0].term)
		space := cap(p.buf)
		p.add(number, found[:n])
		x.held += cap(p.buf) - space
		found = found[n:]
	}
	x.compactIfStale()
}

// stored is the bytes of the segment an index writes.
func stored(t *rapid.T, path string, x *Index) []byte {
	p := flushed(t, path, x)
	defer p.Segment().Release()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// scraps are what the texts to gather are made of: words that stem, names,
// compounds, stop words, writing without spaces, and marks between.
var scraps = append([]string{"the", "of", "and", "Running", "NASA",
	"ran.the-runs", "a/b/c.go", "東京都庁舎", "ー", "é", "I'm", "v2's", ".",
	"!", "\n", ",", strings.Repeat("z", 200), "--force", "$HOME"},
	spoken...)

// TestGatheredAsAllAtOnce gathers texts in parts of every size, and holds
// the segment written to the one that holding all their places gives.
//
//	tests: Index.Add, reading.gather, readingOf
//	behaviour: what is stored of a text is the same however it was read
//	anti-test of: TestPartsSpoilt
//	ft:id=karl.search.index.gathered
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestGatheredAsAllAtOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		parts, whole := New(), New()
		parts.batch = rapid.IntRange(1, 40).Draw(t, "batch")
		// A segment takes ids in order, so only the newest is replaced.
		id := int64(1)
		for range rapid.IntRange(1, 5).Draw(t, "docs") {
			id += rapid.Int64Range(0, 2).Draw(t, "step")
			text := strings.Join(rapid.SliceOfN(rapid.SampledFrom(scraps),
				0, 80).Draw(t, "text"), rapid.SampledFrom(
				[]string{" ", " ", "", "-"}).Draw(t, "between"))
			parts.Add(id, text)
			allAtOnce(whole, id, text)
		}
		got := stored(t, filepath.Join(dir, "parts"), parts)
		want := stored(t, filepath.Join(dir, "whole"), whole)
		if !bytes.Equal(got, want) || parts.held != whole.held {
			t.Fatalf("%d bytes and %d held, want %d and %d", len(got),
				parts.held, len(want), whole.held)
		}
	})
}

// TestEveryWordOfALongTextIsFound adds a text of several parts and asks for
// words and phrases at its ends and across where it was gathered.
//
//	tests: Index.Add, Index.Search
//	behaviour: a long text is found by every word and phrase of it
//	ft:id=karl.search.index.long
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestGatheredAsAllAtOnce
//	added: 2026-12-23
func TestEveryWordOfALongTextIsFound(t *testing.T) {
	t.Parallel()
	words := []string{"opening"}
	for len(words) < 3*batch {
		words = append(words, "filler")
	}
	// A pair of words over each place a part can end.
	for at := batch - 4; at < 3*batch; at += batch / 8 {
		words[at], words[at+1] = "amber", "heron"
	}
	words = append(words, "closing")
	x := New()
	x.Add(1, strings.Join(words, " "))
	for _, query := range []string{"opening", "closing", "heron",
		`"amber heron"`, `"filler closing"`, `"opening filler"`} {
		if got := x.Search(query, 2); len(got) != 1 {
			t.Errorf("%q finds %v", query, got)
		}
	}
	if got := x.Search(`"heron amber"`, 2); len(got) != 0 {
		t.Errorf("found what is not there: %v", got)
	}
}
