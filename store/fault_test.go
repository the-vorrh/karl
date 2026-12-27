// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture/cite"
)

// trip fails one statement, the nth sent after it is set.
type trip struct {
	// left counts statements down to the one that fails.
	left atomic.Int64
	// sprung is set once it has failed one.
	sprung atomic.Bool
}

// TraceQueryStart gives the nth statement a context already cancelled, so
// that it is refused before it is sent.
func (f *trip) TraceQueryStart(
	ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData,
) context.Context {
	if f.left.Add(-1) != 0 {
		return ctx
	}
	f.sprung.Store(true)
	dead, cancel := context.WithCancel(ctx)
	cancel()
	return dead
}

// TraceQueryEnd has nothing to do.
func (f *trip) TraceQueryEnd(
	context.Context, *pgx.Conn, pgx.TraceQueryEndData,
) {
}

// tripped is a store whose statements a trip can fail.
func tripped(t *testing.T) (*Store, *trip) {
	t.Helper()
	s := open(t, pgtest.Fresh(t))
	config := s.pool.Config()
	f := &trip{}
	config.ConnConfig.Tracer = f
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	s.pool.Close()
	s.pool = pool
	return s, f
}

// everyRow is every row the store holds, as one value.
func everyRow(t *testing.T, s *Store) string {
	t.Helper()
	var all strings.Builder
	for _, table := range []string{
		"sessions", "blocks", "events", "places", "names", "marks",
	} {
		var got string
		read := `SELECT coalesce(string_agg(t::text, ';'
			ORDER BY t::text), '') FROM ` + table + ` t`
		if err := s.pool.QueryRow(t.Context(), read).Scan(&got); err != nil {
			t.Fatal(err)
		}
		all.WriteString(table + ":" + got + "\n")
	}
	return all.String()
}

// call is one operation on the store.
type call struct {
	// name is what its errors call it.
	name string
	// run makes it.
	run func(context.Context) error
}

// writes are the operations that change the store, a being a session it
// already holds.
func writes(s *Store, a stream.Session) []call {
	return []call{
		{"put", func(ctx context.Context) error {
			// Two large events fill a block part way through.
			_, err := s.Put(ctx, sess("c"), []stream.Item{
				item("x", 1), item("c", 2), named("nc", 3, "bo"),
				wordy("w1", 4, 100_000), wordy("w2", 5, 100_000)})
			return err
		}},
		{"replace", func(ctx context.Context) error {
			return s.Replace(ctx, a,
				[]stream.Item{item("x", 1), item("z", 3)})
		}},
		{"set mark", func(ctx context.Context) error {
			return s.SetMark(ctx, "src", "2")
		}},
	}
}

// outFirst keeps the error of a read that gives something with it.
func outFirst[T any](_ T, err error) error { return err }

// outBoth is outFirst for a read that gives two things.
func outBoth[T, U any](_ T, _ U, err error) error { return err }

// lookups are the reads by an id, a ref, a cite or a name.
func lookups(s *Store, id int64, short string, ref *cite.Ref) []call {
	return []call{
		{"get", func(c context.Context) error {
			return outFirst(s.Get(c, []int64{id}))
		}},
		{"around", func(c context.Context) error {
			return outFirst(s.Around(c, id, 1))
		}},
		{"cited", func(c context.Context) error {
			return outFirst(s.Cited(c, ref))
		}},
		{"refs", func(c context.Context) error {
			return outFirst(s.Refs(c, short, 1))
		}},
		{"names", func(c context.Context) error {
			return outFirst(s.Names(c))
		}},
		{"mark", func(c context.Context) error {
			return outFirst(s.Mark(c, "src"))
		}},
		{"generation", func(c context.Context) error {
			return outFirst(s.Generation(c))
		}},
		{"sizes", func(c context.Context) error {
			return outFirst(s.Sizes(c))
		}},
	}
}

// streams are the reads of many events.
func streams(s *Store, id int64) []call {
	who := stream.Span{Who: called("ada"), Subs: true}
	return []call{
		{"after", func(c context.Context) error {
			return outFirst(s.After(c, 0, 9))
		}},
		{"span", func(c context.Context) error {
			return outFirst(s.Span(c, who, 9))
		}},
		{"latest", func(c context.Context) error {
			return outBoth(s.Latest(c, who, 9))
		}},
		{"among", func(c context.Context) error {
			return outBoth(s.Among(c, []int64{id}, who))
		}},
		{"nearest", func(c context.Context) error {
			return outBoth(s.Nearest(c, base, who))
		}},
		// From part way through a day, so its events are read.
		{"latest", func(c context.Context) error {
			from := stream.Span{From: minute(2)}
			return outBoth(s.Latest(c, from, 9))
		}},
		{"standing", func(c context.Context) error {
			return outFirst(s.Standing(c))
		}},
		{"holdings", func(c context.Context) error {
			return outFirst(s.Holdings(c, []int64{1}))
		}},
		{"sizes", func(c context.Context) error {
			return outFirst(s.Sizes(c))
		}},
		{"names", func(c context.Context) error {
			return outFirst(s.Names(c))
		}},
	}
}

// failEach makes a call with its first statement failing, then its second,
// until it gets through. check follows every failure.
func failEach(t *testing.T, f *trip, c call, check func()) {
	t.Helper()
	for n := int64(1); ; n++ {
		f.left.Store(n)
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		err := c.run(ctx)
		cancel()
		f.left.Store(0)
		if !f.sprung.Swap(false) {
			if err != nil || n == 1 {
				t.Fatalf("%s: %d statements, then %v", c.name, n-1, err)
			}
			return
		}
		if !errors.Is(err, context.Canceled) ||
			errors.Is(err, ErrNotFound) || errors.Is(err, ErrDamaged) ||
			c.name != "schema" &&
				!strings.HasPrefix(err.Error(), "store: "+c.name) {
			t.Fatalf("%s with statement %d failed: %v", c.name, n, err)
		}
		check()
	}
}

// TestAFailedStatementIsReported fails each statement of each operation in
// turn. A failure must never read as nothing found, and a write that fails
// must leave every row as it was.
//
//	tests: Store.Put, Store.Replace, Store.SetMark, Store.Span
//	behaviour: reports any failed statement and never half writes
//	ft:id=karl.store.fault.any_statement
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestAFailedStatementIsReported(t *testing.T) {
	t.Parallel()
	s, f := tripped(t)
	a := sess("a")
	a.About.SetId("agent-a")
	put(t, s, 3, a, item("x", 1), item("y", 2), named("n", 3, "ada"))
	for _, c := range writes(s, a) {
		before := everyRow(t, s)
		failEach(t, f, c, func() {
			if everyRow(t, s) != before {
				t.Fatalf("%s changed the store and failed", c.name)
			}
		})
	}
	ref, err := cite.Parse("agent-a:1")
	if err != nil {
		t.Fatal(err)
	}
	first := all(t, s)[0]
	reads := lookups(s, first.ID, first.Ref[:4], ref)
	for _, c := range append(reads, streams(s, first.ID)...) {
		failEach(t, f, c, func() {})
	}
}

// TestAFailedAnalyzeIsTriedLater fails each statement of a look at the
// statistics. What was added is still counted until one gets through.
//
//	tests: Store.freshen
//	behaviour: keeps count of what was added until an analyze works
//	ft:id=karl.store.fault.analyze
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestAFailedAnalyzeIsTriedLater(t *testing.T) {
	t.Parallel()
	s, f := tripped(t)
	s.floor = 10
	s.due.Store(10)
	s.added.Store(12)
	var got [][2]int64
	for n := range int64(3) {
		f.left.Store(n + 1)
		s.freshen(t.Context())
		got = append(got, [2]int64{s.added.Load(), s.due.Load()})
	}
	// The first cannot tell what is known, so sets nothing.
	want := [][2]int64{{12, 10}, {12, 22}, {12, 22}}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("failing statement %d left %v", i+1, got[i])
		}
	}
	// Nor is anything set when no connection can be made.
	over, cancel := context.WithCancel(t.Context())
	cancel()
	s.freshen(over)
	if at := [2]int64{s.added.Load(), s.due.Load()}; at != got[2] {
		t.Errorf("with no connection: %v", at)
	}
	s.freshen(t.Context())
	if s.added.Load() != 0 || s.due.Load() != 10 {
		t.Errorf("once it worked: %d, %d", s.added.Load(), s.due.Load())
	}
}

// TestAFailedMigrationLeavesNothing fails each statement of the making of
// the schema, then lets it through.
//
//	tests: migrate
//	behaviour: leaves no table behind when a statement of the schema fails
//	ft:id=karl.store.fault.migration
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestAFailedMigrationLeavesNothing(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	f := &trip{}
	config.ConnConfig.Tracer = f
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const tables = `SELECT count(*) FROM pg_tables
		WHERE schemaname = current_schema()`
	making := call{"schema", func(ctx context.Context) error {
		return migrate(ctx, pool)
	}}
	failEach(t, f, making, func() {
		var n int
		err := pool.QueryRow(t.Context(), tables).Scan(&n)
		if err != nil || n != 0 {
			t.Fatalf("%d tables were left, %v", n, err)
		}
	})
}

// TestAHalfMadeSchemaIsNotKept opens a database where one table's name is
// already taken.
//
//	tests: Open
//	behaviour: makes all of the schema or none of it
//	ft:id=karl.store.fault.schema
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestAHalfMadeSchemaIsNotKept(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	pgtest.Execute(t, url, `CREATE TABLE marks (other int)`)
	s, err := Open(t.Context(), url)
	if err == nil {
		s.Close()
		t.Fatal("opened over another's table")
	}
	if !strings.HasPrefix(err.Error(), "store: schema: version ") {
		t.Errorf("got %v", err)
	}
	pgtest.Execute(t, url, `CREATE TABLE sessions (other int)`)
}
