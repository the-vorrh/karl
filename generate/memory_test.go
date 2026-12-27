// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package generate_test

import (
	"runtime"
	"testing"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/stream"
)

// The two sizes read, and how much more the larger may hold. Keeping even
// one session's events of the larger would be over twice that.
const (
	fewer, more = 4_000, 40_000
	allowed     = 1 << 20
)

// held is how many bytes of the heap are in use.
func held() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

// grown reads a stream of so many events, handing each to keep, and is the
// most the heap grew by while it was read.
func grown(t *testing.T, events int, keep func(stream.Item)) uint64 {
	t.Helper()
	m := generate.New(generate.Plan{Events: events})
	before := held()
	most, n := before, 0
	for source := range m.Sources() {
		for item := range source.Items {
			keep(item)
			e := item.Event
			if e.HasName() || e.HasRecord() {
				continue
			}
			if n++; n%1000 == 0 {
				most = max(most, held())
			}
		}
	}
	if n != events {
		t.Fatalf("%d events of %d", n, events)
	}
	return most - before
}

// TestConstantMemory reads two streams, one ten times the other. It does
// not run beside other tests, which would share its heap.
//
//	tests: Made.Sources
//	behaviour: ten times the events take no more memory to read
//	ft:id=karl.generate.memory
//	ft:role=correctness
//	ft:inputs=seeded-rng:0
//	ft:constraints=deterministic
//	ft:objective=allocs
//	added: 2026-12-22
func TestConstantMemory(t *testing.T) {
	drop := func(stream.Item) {}
	small, large := grown(t, fewer, drop), grown(t, more, drop)
	if large > small+allowed {
		t.Fatalf("%d bytes for %d events, %d for %d",
			small, fewer, large, more)
	}
}

// TestKeptMemorySeen keeps what it reads, which the measure must see.
//
//	tests: Made.Sources
//	behaviour: a reader that keeps every event is measured as growing
//	anti-test of: TestConstantMemory
//	ft:id=karl.generate.memory_seen
//	ft:role=correctness
//	ft:inputs=seeded-rng:0
//	ft:constraints=deterministic
//	ft:objective=allocs
//	added: 2026-12-22
func TestKeptMemorySeen(t *testing.T) {
	var all []stream.Item
	keep := func(item stream.Item) { all = append(all, item) }
	if got := grown(t, more, keep); got <= 2*allowed {
		t.Fatalf("%d events kept, %d bytes seen", len(all), got)
	}
	runtime.KeepAlive(all)
}

// BenchmarkEvents times the making of events.
//
//	tests: Made.Sources
//	behaviour: reports how many events a second are made
//	ft:id=karl.generate.events_rate
//	ft:role=hot-path
//	ft:inputs=seeded-rng:0
//	ft:constraints=deterministic;clock-sensitive
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkEvents(b *testing.B) {
	m := generate.New(generate.Plan{Events: 100_000})
	for b.Loop() {
		for source := range m.Sources() {
			for range source.Items {
			}
		}
	}
	events := float64(b.N) * 100_000
	b.ReportMetric(events/b.Elapsed().Seconds(), "events/s")
}
