// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/generate"
)

// large is a plan of the size a busy machine might hold.
var large = generate.Plan{Seed: 1, Sessions: 400, Events: 200_000}

// databaseBytes is how much disk the tables at url take.
func databaseBytes(b *testing.B, url string) int64 {
	b.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var n int64
	const size = `SELECT sum(pg_total_relation_size(oid))::bigint
		FROM pg_class WHERE relkind = 'r'
		AND relnamespace = current_schema()::regnamespace`
	if err := conn.QueryRow(ctx, size).Scan(&n); err != nil {
		b.Fatal(err)
	}
	return n
}

// fileBytes is the size of a file.
func fileBytes(b *testing.B, path string) int64 {
	b.Helper()
	info, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	return info.Size()
}

// findTimes is how long each question takes to find, shortest first. It
// logs the words of the slowest.
func findTimes(b *testing.B, w *world) []time.Duration {
	b.Helper()
	var took []time.Duration
	worst, words := time.Duration(0), ""
	for _, q := range w.made.Questions() {
		start := time.Now()
		_, err := w.recall.Find(context.Background(), terms(q), q.Span, 3)
		if err != nil {
			b.Fatal(err)
		}
		one := time.Since(start)
		if took = append(took, one); one > worst {
			worst, words = one, terms(q)
		}
	}
	b.Logf("slowest: %q, %v", words, worst)
	slices.Sort(took)
	return took
}

// timed is how long something took, in seconds.
func timed(do func()) float64 {
	start := time.Now()
	do()
	return time.Since(start).Seconds()
}

// BenchmarkLarge collects, follows and asks a large stream once. Run it
// with -benchtime=1x. It reports and holds nothing to a time.
//
//	tests: collect.Run, Recall.Follow, Recall.Find
//	behaviour: reports the rate, time and disk of a large stream
//	ft:id=karl.trial.large
//	ft:role=hot-path
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic;short-gated;clock-sensitive
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkLarge(b *testing.B) {
	if testing.Short() {
		b.Skip("large")
	}
	for b.Loop() {
		w := opened(b, large)
		var added int
		collected := timed(func() { added = w.gather(b, w.sources).Added })
		followed := timed(func() { w.follow(b) })
		report(b, w, added, collected, followed)
	}
}

// report reports what was measured.
func report(
	b *testing.B, w *world, added int, collected, followed float64,
) {
	b.Helper()
	took := findTimes(b, w)
	ms := func(d time.Duration) float64 { return d.Seconds() * 1000 }
	b.ReportMetric(float64(added), "events")
	b.ReportMetric(float64(added)/collected, "collected/s")
	b.ReportMetric(followed, "follow-s")
	b.ReportMetric(float64(databaseBytes(b, w.url))/1e6, "database-MB")
	b.ReportMetric(float64(fileBytes(b, w.index))/1e6, "index-MB")
	b.ReportMetric(ms(took[len(took)/2]), "find-median-ms")
	b.ReportMetric(ms(took[len(took)-1]), "find-worst-ms")
	b.ReportMetric(float64(len(took)), "finds")
}
