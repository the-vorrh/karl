// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/cite"
	"github.com/uber-go/tally/v4"
)

// every runs each of the store's operations once, on a little.
func every(ctx context.Context, t *testing.T, s *Store) {
	ref, err := cite.Parse("agent-a:1")
	if err != nil {
		t.Fatal(err)
	}
	a := sess("a")
	a.About.SetId("agent-a")
	_, _ = s.Put(ctx, a, []stream.Item{item("x", 1), named("n", 2, "ada")})
	_ = s.Replace(ctx, a, []stream.Item{item("x", 1), item("y", 2)})
	got, _ := s.After(ctx, 0, 9)
	_, _ = s.Get(ctx, []int64{got[0].ID})
	_, _ = s.Span(ctx, stream.Span{Who: of("a")}, 9)
	_, _, _ = s.Latest(ctx, stream.Span{}, 9)
	_, _, _ = s.Among(ctx, []int64{got[0].ID}, stream.Span{})
	_, _, _ = s.Nearest(ctx, base, stream.Span{})
	_, _ = s.Around(ctx, got[0].ID, 1)
	_, _ = s.Cited(ctx, ref)
	_, _ = s.Refs(ctx, got[0].Ref[:4], 1)
	_, _ = s.Names(ctx)
	_, _ = s.Generation(ctx)
	_ = s.SetMark(ctx, "a", "1")
	_, _ = s.Mark(ctx, "a")
	_, _ = s.Sizes(ctx)
}

// stages are the operations and stages every one of them should report.
var stages = map[string]string{
	"put": "prepare lock find lay insert places count names",
	"replace": "lock prepare release discard find lay insert places count " +
		"names retire fetch unpack",
	"after":   "rows holders fetch unpack",
	"get":     "rows holders fetch unpack",
	"span":    "who rows holders fetch unpack",
	"latest":  "rows holders fetch unpack tally",
	"among":   "query count",
	"nearest": "rows holders fetch unpack",
	"around":  "rows holders fetch unpack",
	"cited":   "sessions rows holders fetch unpack",
	"refs":    "rows holders fetch unpack",
	"names":   "", "generation": "", "setmark": "", "mark": "", "sizes": "",
}

// wanted is every name that a time should be under.
func wanted() []string {
	var all []string
	for op, parts := range stages {
		all = append(all, "store."+op)
		for _, part := range strings.Fields(parts) {
			all = append(all, "store."+op+"/"+part)
		}
	}
	slices.Sort(all)
	return all
}

// TestEveryOperationIsTimed runs each and reads the names reported, and a
// few of the counts.
//
//	tests: Store.Put, Store.Replace, Store.After, Store.Sizes
//	behaviour: each operation reports its time, its stages and its counts
//	ft:id=karl.store.measure.every
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-by=TestNothingIsGatheredWithout
//	added: 2026-12-22
func TestEveryOperationIsTimed(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	scope := tally.NewTestScope("", nil)
	g := measure.New(measure.Config{Scope: scope})
	every(measure.With(t.Context(), g), t, s)
	var got []string
	for id := range maps.Keys(scope.Snapshot().Histograms()) {
		got = append(got, strings.TrimSuffix(id, "+"))
	}
	slices.Sort(got)
	if !slices.Equal(got, wanted()) {
		t.Errorf("timed %q\nwant %q", got, wanted())
	}
	counts := scope.Snapshot().Counters()
	for name, n := range map[string]int64{"store.put:added+": 2,
		"store.put:events+": 2, "store.among:asked+": 1,
		"store.after:rows+": 2, "store.after:blocks+": 1} {
		if c := counts[name]; c == nil || c.Value() != n {
			t.Errorf("%s is %v, want %d", name, c, n)
		}
	}
}

// sized puts two sessions, one named, and settles the server's counts.
func sized(t *testing.T) *Store {
	t.Helper()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 3, sess("a"), item("x", 1), item("y", 2), named("n", 3, "ada"))
	put(t, s, 1, sess("b"), answer("z", 1, "out"))
	// Each connection tells the server what it wrote only now and then.
	for _, conn := range s.pool.AcquireAllIdle(t.Context()) {
		_, err := conn.Exec(t.Context(),
			"SELECT pg_stat_force_next_flush()")
		conn.Release()
		if err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// TestSizes says how much is held, and how many bytes each table and index
// takes, from an empty store and then a little.
//
//	tests: Store.Sizes
//	behaviour: events, blocks, sessions, names and bytes are reported
//	ft:id=karl.store.measure.sizes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSizes(t *testing.T) {
	t.Parallel()
	empty := open(t, pgtest.Fresh(t))
	cases := map[*Store]map[string]int64{
		empty:    {"events": 0, "blocks": 0, "sessions": 0, "names": 0},
		sized(t): {"events": 4, "blocks": 2, "sessions": 2, "names": 1},
	}
	for s, want := range cases {
		got, err := s.Sizes(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for what, n := range want {
			if got[what] != n {
				t.Errorf("%s is %d, want %d", what, got[what], n)
			}
		}
		if got["bytes.events"] < 8192 || got["bytes.events_pkey"] < 8192 ||
			got["bytes.blocks"] < 8192 {
			t.Errorf("bytes %v", got)
		}
	}
}

// benchSpan reads a forum of a few hundred events, over and over.
func benchSpan(b *testing.B, ctx context.Context) {
	s := open(b, pgtest.Fresh(b))
	put(b, s, 200, sess("a"), lines("x", 200)...)
	user := stream.Span{Roles: []vulturev1.Role{vulturev1.Role_ROLE_USER}}
	b.ResetTimer()
	for b.Loop() {
		if _, err := s.Span(ctx, user, 100); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSpan is a read of a hundred events with nothing measured.
//
//	tests: Store.Span
//	behaviour: the cost of a span of a hundred events, unmeasured
//	ft:id=karl.store.measure.bench_span
//	ft:role=hot-path
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkSpan(b *testing.B) {
	benchSpan(b, context.Background())
}

// BenchmarkSpanMeasured is the same read, gathered into a scope. The two
// say what measuring costs.
//
//	tests: Store.Span, measure.Begin
//	behaviour: the cost of the same span, measured
//	ft:id=karl.store.measure.bench_span_measured
//	ft:role=hot-path
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkSpanMeasured(b *testing.B) {
	g := measure.New(measure.Config{Scope: tally.NewTestScope("", nil)})
	benchSpan(b, measure.With(context.Background(), g))
}
