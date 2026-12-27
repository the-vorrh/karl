// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// holdKey holds an event key in an open transaction, so that a write of the
// same key stops part way until the returned function lets go.
func holdKey(t *testing.T, s *Store, key string) (release func()) {
	t.Helper()
	ctx := t.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const take = `INSERT INTO events
		(ref, kind, medium, block, start, length)
		VALUES ($1, 0, '', 0, 0, 0)`
	if _, err := tx.Exec(ctx, take, refOf(key)); err != nil {
		t.Fatal(err)
	}
	return func() { _ = tx.Rollback(ctx) }
}

// waiting reports how many of the database's connections wait on a lock.
func waiting(t *testing.T, s *Store) int {
	t.Helper()
	const count = `SELECT count(*) FROM pg_stat_activity
		WHERE application_name = current_setting('application_name')
		AND wait_event_type = 'Lock'`
	var n int
	if err := s.pool.QueryRow(t.Context(), count).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// until asks over and over for something that is bound to happen, since the
// server says nothing when a connection starts to wait. If it never does,
// the run's own time limit ends the test.
func until(t *testing.T, so func() bool) {
	t.Helper()
	for !so() {
		runtime.Gosched()
	}
}

// closed says whether a channel has been closed.
func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// overtake stops one writer after it has drawn an id, then starts another.
// The second must not commit a higher id first, or a follower would skip
// the lower one.
func overtake(t *testing.T, s *Store, slow func()) {
	release := holdKey(t, s, "x:2")
	defer release()
	var first, second sync.WaitGroup
	first.Go(slow)
	until(t, func() bool { return waiting(t, s) == 1 })
	done := make(chan struct{})
	second.Go(func() {
		defer close(done)
		put(t, s, 1, sess("b"), item("y", 1))
	})
	until(t, func() bool { return waiting(t, s) == 2 || closed(done) })
	keys(t, all(t, s))
	release()
	first.Wait()
	second.Wait()
	keys(t, all(t, s), "x:1", "x:2", "y")
}

// TestLaterPutWaits holds a later writer behind a Put.
//
//	tests: Store.Put
//	behaviour: holds a later writer until a put has committed
//	ft:id=karl.store.order.later_put_waits
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestLaterPutWaits(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	overtake(t, s, func() { put(t, s, 2, sess("a"), lines("x", 2)...) })
}

// TestLaterReplaceWaits holds a later writer behind a Replace.
//
//	tests: Store.Replace
//	behaviour: holds a later writer until a replace has committed
//	ft:id=karl.store.order.later_replace_waits
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestLaterReplaceWaits(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	overtake(t, s, func() { replace(t, s, sess("a"), lines("x", 2)...) })
}

// TestOneStoreServesManyGoroutines is for the race detector: writers and
// readers on one store at once.
//
//	tests: Store.Put, Store.After
//	behaviour: one store takes writes and reads from several goroutines
//	ft:id=karl.store.order.one_store_many_goroutines
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe;postgres
//	ft:objective=none
//	ft:no-antitest=covered-by=TestLaterPutWaits
//	added: 2026-12-22
func TestOneStoreServesManyGoroutines(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	var group sync.WaitGroup
	for w := range 4 {
		group.Go(func() {
			prefix := fmt.Sprint(w)
			put(t, s, 3, sess(prefix), lines(prefix, 3)...)
			all(t, s)
		})
	}
	group.Wait()
	if got := all(t, s); len(got) != 12 {
		t.Errorf("%d events of 12 were stored", len(got))
	}
}

// TestIdleBoundIsSet checks what a pool asks of the server by default.
//
//	tests: Open
//	behaviour: bounds idle transactions on every connection
//	ft:id=karl.store.order.idle_bound_is_set
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-by=TestHungWriterIsCutOff
//	added: 2026-12-22
func TestIdleBoundIsSet(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	const show = `SHOW idle_in_transaction_session_timeout`
	var got string
	if err := s.pool.QueryRow(t.Context(), show).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "1min" {
		t.Fatalf("idle transactions are bounded at %q", got)
	}
}

// TestHungWriterIsCutOff takes the writers' lock and goes quiet. Another
// writer must get it once the server ends the quiet one. The server does
// that by its own clock, which is the thing under test, so a short bound is
// set and nothing here times it.
//
//	tests: Open, Store.Put
//	behaviour: frees the writers' lock from a writer gone quiet
//	ft:id=karl.store.order.hung_writer_is_cut_off
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=clock-sensitive;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestHungWriterIsCutOff(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	hung := open(t, url+"&idle_in_transaction_session_timeout=300ms")
	s := open(t, url)
	tx, err := hung.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), lockWriters, lockSpace); err != nil {
		t.Fatal(err)
	}
	items := []stream.Item{item("x", 1)}
	if _, err := s.Put(t.Context(), sess("a"), items); err != nil {
		t.Fatalf("still locked out: %v", err)
	}
}

// cancelMidway starts a write of several chunks, stops it in the second,
// cancels it there, and checks that the next write does not wait on it.
func cancelMidway(
	t *testing.T, s *Store,
	write func(context.Context, []stream.Item) error,
) {
	t.Helper()
	s.chunk = 4
	release := holdKey(t, s, "x:6")
	defer release()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	items := append(lines("x", 11), named("gone", 9999, "gone"))
	done := make(chan error)
	go func() { done <- write(ctx, items) }()
	until(t, func() bool { return waiting(t, s) == 1 })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled write gave %v", err)
	}
	put(t, s, 1, sess("b"), item("y", 1))
}

// TestCancelledPutLeavesNothing cancels a Put part way through.
//
//	tests: Store.Put
//	behaviour: leaves nothing of a put cancelled part way
//	anti-test of: TestPutLargeBatch
//	ft:id=karl.store.order.cancelled_put_leaves_nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestCancelledPutLeavesNothing(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	cancelMidway(t, s, func(ctx context.Context, items []stream.Item) error {
		_, err := s.Put(ctx, sess("a"), items)
		return err
	})
	keys(t, all(t, s), "y")
	keys(t, spanned(t, s, stream.Span{Who: of("a")}))
	listed(t, s)
}

// TestCancelledReplaceLeavesAll cancels a Replace part way through, and
// expects the session to hold what it did before.
//
//	tests: Store.Replace
//	behaviour: leaves a session as it was after a cancelled replace
//	anti-test of: TestReplaceLargeBatch
//	ft:id=karl.store.order.cancelled_replace_leaves_all
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestCancelledReplaceLeavesAll(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	start := generation(t, s)
	put(t, s, 4, sess("a"),
		append(lines("old", 3), named("n", 9, "ada"))...)
	cancelMidway(t, s, func(ctx context.Context, items []stream.Item) error {
		return s.Replace(ctx, sess("a"), items)
	})
	keys(t, spanned(t, s, stream.Span{Who: called("ada")}),
		"old:1", "old:2", "old:3")
	keys(t, all(t, s), "old:1", "old:2", "old:3", "y")
	listed(t, s,
		Named{Name: "ada", Sessions: 1, First: minute(1), Last: minute(3)})
	if generation(t, s) != start {
		t.Error("a cancelled replace raised the generation")
	}
}
