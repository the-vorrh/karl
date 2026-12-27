// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// memory are the sizes of BenchmarkMemory, in events.
var memory = flag.String("memory", "15000,45000,135000",
	"events at each size of BenchmarkMemory")

// held is how much of the heap is in use.
func held() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// loaded is an index of a made history, built as a follow would build it,
// with no store: each event as the store would give it, and each session's
// holdings. Segments are written and merged as they fill.
func loaded(ctx context.Context, b *testing.B, events int) *Recall {
	b.Helper()
	r, err := Open(ctx, nil, indexPath(b))
	if err != nil {
		b.Fatal(err)
	}
	p := &pass{st: r.cur, writer: true, name: manifestName}
	m := sofar{ids: map[string]int64{}, holdings: map[int64][]int64{},
		words: newTexture(1)}
	plan := generate.Plan{Seed: 1, Sessions: max(48, events/500),
		Events: events}
	for source, err := range generate.New(plan).Sources() {
		if err != nil {
			b.Fatal(err)
		}
		batch := m.batch(b, source)
		p.st.roster.meet(m.standing[len(m.standing)-1:])
		r.add(p.st, batch)
		if r.full(p.st) {
			due(b, ctx, r, p)
		}
	}
	p.st.seated(m.standing, m.written, m.holdings)
	due(b, ctx, r, p)
	return r
}

// due writes what is in memory, and merges what that leaves to merge.
func due(b *testing.B, ctx context.Context, r *Recall, p *pass) {
	b.Helper()
	if err := r.flush(ctx, p); err != nil {
		b.Fatal(err)
	}
	if err := r.merges(ctx, p); err != nil {
		b.Fatal(err)
	}
}

// sofar is a generated history as far as it has been made.
type sofar struct {
	ids      map[string]int64
	standing []store.Standing
	written  []int64
	holdings map[int64][]int64
	words    *texture
}

// batch is a source's events that are new, as the store would give them.
func (m *sofar) batch(b *testing.B, source stream.Source) []store.Stored {
	b.Helper()
	sid := int64(len(m.standing) + 1)
	about := source.Session.About
	m.standing = append(m.standing, store.Standing{ID: sid,
		Key: source.Session.Key, Platform: source.Session.Platform,
		Native: about.GetId(), Parent: about.GetParentSession(),
		Called: "made", Mark: 1})
	m.written = append(m.written, sid)
	var batch []store.Stored
	for item, err := range source.Items {
		if err != nil {
			b.Fatal(err)
		}
		id, seen := m.ids[item.Key]
		if !seen {
			id = int64(len(m.ids) + 1)
			m.ids[item.Key] = id
			m.words.dress(item.Event)
			sum := sha256.Sum256([]byte(item.Key))
			batch = append(batch, store.Stored{ID: id, Time: item.Time,
				Event: item.Event, Ref: hex.EncodeToString(sum[:16]),
				Held: []store.Held{{Position: item.Position,
					Session: source.Session}}})
		}
		m.holdings[sid] = append(m.holdings[sid], id)
	}
	return batch
}

// timedCommon is how long the commonest word takes to find, at best of
// three, how many match, in how many moments and what one asking allocates.
func timedCommon(r *Recall) (
	best time.Duration, matches, moments int, allocated uint64,
) {
	word := newTexture(1).common[0]
	best = time.Hour
	var before, after runtime.MemStats
	for range 3 {
		runtime.ReadMemStats(&before)
		start := time.Now()
		g, err := r.gather(context.Background(), word, stream.Span{}, 10)
		if err != nil {
			panic(err)
		}
		best = min(best, time.Since(start))
		matches, moments = g.answer.Total, g.answer.Moments
		runtime.ReadMemStats(&after)
		allocated = after.TotalAlloc - before.TotalAlloc
	}
	return best, matches, moments, allocated
}

// whole says what one size came to, apart from its parts: what it has on
// disk, the heap before and after collecting, and what the process holds.
func whole(b *testing.B, r *Recall, events int) string {
	b.Helper()
	st := r.cur
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	live := held()
	runtime.ReadMemStats(&after)
	best, matches, made, allocated := timedCommon(r)
	return fmt.Sprintf("%d events, %d documents, %d segments: disk %d "+
		"B/event, live %.0f MB, before collecting %.0f MB, held from "+
		"the system %.0f MB, a common word in %d matches and %d "+
		"moments %v allocating %d MB", events,
		st.live(), len(st.pieces), r.Bytes()/int64(events),
		float64(live)/1e6, float64(before.HeapAlloc)/1e6,
		float64(after.HeapSys-after.HeapReleased)/1e6, matches, made,
		best, allocated/1e6)
}

// parts drops the parts of a state one at a time, and says what each held.
func parts(st *state) (names []string, sizes []int64) {
	last := held()
	drop := func(name string, let func()) {
		let()
		now := held()
		names, sizes = append(names, name), append(sizes, last-now)
		last = now
	}
	drop("memory words", func() { st.index = nil })
	drop("memory notes", func() { st.docs = nil })
	drop("paths", func() { st.paths = nil })
	drop("roster", func() { st.roster = nil })
	drop("segments", func() { st.retire() })
	drop("rest", func() {
		st.gaps, st.sessions, st.numbers = nil, nil, nil
	})
	return names, sizes
}

// timed builds an index and reports what it came to, how long it took and
// how much was written to make it.
func timed(b *testing.B, events int) *Recall {
	b.Helper()
	var told measure.Story
	g := measure.New(measure.Config{
		Limits: map[string]time.Duration{"built": 0},
		Keep:   func(s measure.Story) { told = s }})
	ctx, m := measure.Begin(measure.With(context.Background(), g), "built")
	var err error
	start := time.Now()
	r := loaded(ctx, b, events)
	took := time.Since(start)
	m.End(&err)
	n := told.Counts
	b.Logf("%s; built in %v: %d flushes of %d MB, %d merges of %d MB",
		whole(b, r, events), took, n["flushes"], n["flushed-bytes"]/1e6,
		n["merges"], n["merged-bytes"]/1e6)
	return r
}

// BenchmarkMemory builds an index of each size and reports the memory of
// each part, and where the trend leads at five million events. Run it with
// -benchtime=1x -v.
//
//	tests: Recall.add, Recall.flush, Recall.merges
//	behaviour: reports the index's memory by part
//	ft:id=karl.recall.memory.parts
//	ft:role=performance
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic;short-gated
//	ft:objective=throughput
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkMemory(b *testing.B) {
	if testing.Short() {
		b.Skip("large")
	}
	for b.Loop() {
		var rows []string
		var all [][]int64
		var sizes []int
		var names []string
		for _, one := range strings.Split(*memory, ",") {
			events, err := strconv.Atoi(strings.TrimSpace(one))
			if err != nil || events <= 0 {
				b.Fatalf("-memory %q", *memory)
			}
			r := timed(b, events)
			got, part := parts(r.cur)
			names, all = got, append(all, part)
			sizes = append(sizes, events)
		}
		for i, name := range names {
			row := fmt.Sprintf("%-22s", name)
			for _, took := range all {
				row += fmt.Sprintf(" %8.1f MB", float64(took[i])/1e6)
			}
			last := len(sizes) - 1
			per := float64(all[last][i]) / float64(sizes[last])
			row += fmt.Sprintf(" %5.0f B/event %6.2f GB at 5M",
				per, per*far5/1e9)
			rows = append(rows, row)
		}
		b.Log("\n" + strings.Join(rows, "\n"))
	}
}

// far5 is the size the trend is carried to.
const far5 = 5_000_000
