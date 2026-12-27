// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package search

import (
	"context"
	"flag"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/search/segment"
)

// benchDocs is the size of the corpus searched and measured.
var benchDocs = flag.Int("benchdocs", 100_000, "documents to benchmark")

// vocabulary is the number of made up words.
const vocabulary = 50_000

// glue are the little words that make up much of English prose.
var glue = strings.Fields("the the the a a and of to to in is it that for " +
	"on with as this was be are not we i you by or but if at from")

// endings are what invented words take, the bare form most often.
var endings = []string{"", "", "", "", "", "", "", "", "", "", "", "",
	"s", "s", "s", "ed", "ed", "ing", "ing", "er", "ation", "ly"}

// corpus makes short documents shaped like English prose out of invented
// words, common ones far more often than rare, with a path, version or
// hash here and there.
type corpus struct {
	// r is seeded, so every run sees the same text.
	r *rand.Rand
	// pick chooses a word's rank.
	pick *rand.Zipf
	// words are the vocabulary, commonest first.
	words []string
}

// newCorpus builds the vocabulary.
func newCorpus() *corpus {
	r := rand.New(rand.NewPCG(1, 2))
	c := &corpus{r: r, pick: rand.NewZipf(r, 1.1, 4, vocabulary-1)}
	syllables := strings.Fields("ba ko ri mu te na zo fi lu pe da go shi " +
		"ven tor mal quin ster plo gra")
	for i := range vocabulary {
		word := ""
		for n := i + len(syllables); n > 0; n /= len(syllables) {
			word += syllables[n%len(syllables)]
		}
		c.words = append(c.words, word)
	}
	return c
}

// word draws one word.
func (c *corpus) word() string {
	return c.words[c.pick.Uint64()]
}

// prose writes about thirty words, two in five of them little ones, in
// sentences of about a dozen.
func (c *corpus) prose(text *strings.Builder) {
	opens := true
	for range 5 + c.r.IntN(50) {
		word := glue[c.r.IntN(len(glue))]
		if c.r.IntN(5) >= 2 {
			word = c.word() + endings[c.r.IntN(len(endings))]
		}
		if opens {
			word = strings.ToUpper(word[:1]) + word[1:]
		}
		opens = c.r.IntN(12) == 0
		text.WriteString(word)
		if opens {
			text.WriteByte('.')
		}
		text.WriteByte(' ')
	}
}

// doc makes a document of prose with now and then a compound.
func (c *corpus) doc() string {
	var text strings.Builder
	c.prose(&text)
	switch c.r.IntN(10) {
	case 0:
		fmt.Fprintf(&text, "%s/%s.go:%d", c.word(), c.word(), c.r.IntN(400))
	case 1:
		fmt.Fprintf(&text, "v%d.%d.%d --%s", c.r.IntN(3), c.r.IntN(20),
			c.r.IntN(20), c.word())
	case 2:
		fmt.Fprintf(&text, "%016x%016x", c.r.Uint64(), c.r.Uint64())
	}
	return text.String()
}

// build indexes n documents and returns the bytes of text they held.
func build(n int) (*Index, int) {
	c, x, size := newCorpus(), New(), 0
	for i := range n {
		text := c.doc()
		size += len(text)
		x.Add(int64(i), text)
	}
	return x, size
}

// shared is the corpus that the search benchmarks have in common.
var shared = sync.OnceValue(func() *Index {
	x, _ := build(*benchDocs)
	return x
})

// BenchmarkAdd measures indexing one document.
//
//	tests: Index.Add
//	behaviour: measures indexing one document
//	ft:id=search.bench.bench_add
//	ft:role=hot-path
//	ft:inputs=seeded-rng
//	ft:constraints=clock-sensitive
//	ft:objective=allocs
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkAdd(bench *testing.B) {
	c, texts, size := newCorpus(), make([]string, 20_000), 0
	for i := range texts {
		texts[i] = c.doc()
		size += len(texts[i])
	}
	x, id := New(), 0
	bench.SetBytes(int64(size / len(texts)))
	bench.ReportAllocs()
	for bench.Loop() {
		x.Add(int64(id), texts[id%len(texts)])
		id++
	}
}

// queries are the shapes of search worth timing.
func queries() map[string]string {
	w := newCorpus().words
	return map[string]string{
		"rare":     w[20_000],
		"common":   w[0],
		"three":    w[3] + " " + w[50] + " " + w[900],
		"compound": "v1.7.3",
		"stemmed":  w[3] + "ing",
		"phrase":   `"` + w[0] + " " + w[1] + `"`,
		"glued":    `"` + w[0] + " of the " + w[1] + `"`,
	}
}

// BenchmarkSearch measures a search for the best ten.
//
//	tests: Index.Search
//	behaviour: measures searches for the best ten
//	ft:id=search.bench.bench_search
//	ft:role=hot-path
//	ft:inputs=seeded-rng
//	ft:constraints=clock-sensitive
//	ft:objective=allocs
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkSearch(bench *testing.B) {
	for name, q := range queries() {
		bench.Run(name, func(bench *testing.B) {
			x := shared()
			bench.ReportAllocs()
			for bench.Loop() {
				x.Search(q, 10)
			}
			bench.ReportMetric(float64(len(x.Search(q, *benchDocs))), "matches")
		})
	}
}

// heap is the memory in use once garbage is collected.
func heap() uint64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// BenchmarkFootprint measures what a document costs in memory and on
// disk, and how long writing and opening it take.
//
//	tests: Index.Add, Index.Write, segment.Open
//	behaviour: measures memory, disk and opening per document
//	ft:id=search.bench.bench_footprint
//	ft:role=hot-path
//	ft:inputs=seeded-rng
//	ft:constraints=clock-sensitive
//	ft:objective=throughput+compactness
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkFootprint(bench *testing.B) {
	for bench.Loop() {
		before := heap()
		x, text := build(*benchDocs)
		per := float64(*benchDocs)
		bench.ReportMetric(float64(heap()-before)/per, "heap-B/doc")
		bench.ReportMetric(float64(text)/per, "text-B/doc")
		listed := 0
		for _, p := range x.terms {
			listed += len(p.buf)
		}
		bench.ReportMetric(float64(listed)/per, "postings-B/doc")
		bench.ReportMetric(float64(placeBytes(x))/per, "position-B/doc")
		bench.ReportMetric(float64(len(x.terms))/per, "terms/doc")
		timeStorage(bench, x)
	}
}

// placeBytes is how much of the lists is positions.
func placeBytes(x *Index) int {
	total := 0
	for _, p := range x.terms {
		for c := (cursor{rest: p.buf}); c.next(); {
			total += len(c.raw)
		}
	}
	return total
}

// timeStorage reports the size of the segment and the time to write it and
// to open it again.
func timeStorage(bench *testing.B, x *Index) {
	path := filepath.Join(bench.TempDir(), "s")
	start := time.Now()
	w, err := segment.Create(path, 0, segment.Sync)
	if err != nil {
		bench.Fatal(err)
	}
	if err := x.Write(w, none); err != nil {
		bench.Fatal(err)
	}
	s, err := w.Finish()
	if err != nil {
		bench.Fatal(err)
	}
	bench.ReportMetric(time.Since(start).Seconds()*1000, "write-ms")
	bench.ReportMetric(float64(s.Size())/float64(x.Len()), "disk-B/doc")
	s.Release()
	start = time.Now()
	again, err := segment.Open(context.Background(), path)
	if err != nil {
		bench.Fatal(err)
	}
	bench.ReportMetric(time.Since(start).Seconds()*1000, "open-ms")
	again.Release()
}

// BenchmarkSearchIn measures a filtered search of the commonest word,
// with a filter that accepts everything and one that accepts little.
//
//	tests: Index.SearchIn
//	behaviour: measures a filtered search of a common word
//	ft:id=search.bench.bench_search_in
//	ft:role=hot-path
//	ft:inputs=seeded-rng
//	ft:constraints=clock-sensitive
//	ft:objective=allocs
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkSearchIn(bench *testing.B) {
	keeps := map[string]func(int64) bool{
		"all":   func(int64) bool { return true },
		"a1000": func(id int64) bool { return id%1000 == 0 },
	}
	for name, keep := range keeps {
		bench.Run(name, func(bench *testing.B) {
			x, q := shared(), queries()["common"]
			bench.ReportAllocs()
			for bench.Loop() {
				x.SearchIn(q, 10, keep)
			}
		})
	}
}

// replace gives the documents numbered from up to to new text.
func replace(x *Index, c *corpus, from, to int) {
	for i := from; i < to; i++ {
		x.Add(int64(i), c.doc())
	}
}

// BenchmarkReplaced measures searching while replaced documents are still
// listed: one of them, and as many as there can be.
//
//	tests: Index.Search, Index.holders
//	behaviour: measures searching over replaced documents
//	ft:id=search.bench.bench_replaced
//	ft:role=hot-path
//	ft:inputs=seeded-rng
//	ft:constraints=clock-sensitive
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkReplaced(bench *testing.B) {
	n := *benchDocs
	x, _ := build(n)
	c, done := newCorpus(), 0
	for _, stage := range []struct {
		name string
		dead int
	}{{"one", 1}, {"half", n}} {
		replace(x, c, done, stage.dead)
		done = stage.dead
		for name, q := range queries() {
			bench.Run(stage.name+"/"+name, func(bench *testing.B) {
				for bench.Loop() {
					x.Search(q, 10)
				}
			})
		}
	}
}

// BenchmarkRebuild times the one Add that has to rebuild the lists, when
// replaced documents have come to outnumber the live ones.
//
//	tests: Index.compactIfStale
//	behaviour: measures the add that rebuilds the lists
//	ft:id=search.bench.bench_rebuild
//	ft:role=hot-path
//	ft:inputs=seeded-rng
//	ft:constraints=clock-sensitive
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkRebuild(bench *testing.B) {
	n := max(*benchDocs, compactAt)
	for bench.Loop() {
		x, _ := build(n)
		c := newCorpus()
		replace(x, c, 0, n)
		start := time.Now()
		x.Add(0, c.doc())
		bench.ReportMetric(time.Since(start).Seconds()*1000, "rebuild-ms")
		if x.dead() != 0 {
			bench.Fatal("no rebuild happened")
		}
	}
}
