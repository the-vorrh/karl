// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/measure"
	"github.com/uber-go/tally/v4"
)

// eager opens a store that analyzes from ten events up.
func eager(t *testing.T, url string) *Store {
	s := open(t, url)
	s.floor = 10
	s.due.Store(s.floor)
	return s
}

// analyzable is an eager store on nothing, and a scope that hears of it.
func analyzable(t *testing.T) (*Store, context.Context, tally.TestScope) {
	s := eager(t, pgtest.Fresh(t))
	scope := tally.NewTestScope("", nil)
	g := measure.New(measure.Config{Scope: scope})
	return s, measure.With(t.Context(), g), scope
}

// seen waits for what runs after a write and says how many events and
// places the statistics then hold, -1 being never looked at.
func seen(t *testing.T, s *Store) [2]int {
	t.Helper()
	s.background.Wait()
	const read = `SELECT reltuples::int FROM pg_class
		WHERE oid = $1::text::regclass`
	return [2]int{number(t, s, read, "events"), number(t, s, read, "places")}
}

// TestStatisticsFollowALoad checks that the statistics are taken once
// enough has been added, not before, and again only after a fair share
// more.
//
//	tests: Store.Put, Store.Replace, Store.grown, Store.freshen
//	behaviour: analyzes once enough is added, and then only after more
//	ft:id=karl.store.analyze.follows_a_load
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestStatisticsFollowALoad(t *testing.T) {
	t.Parallel()
	s, ctx, scope := analyzable(t)
	all := lines("x", 80)
	steps := []struct{ put, want int }{
		{9, -1}, {20, 29}, {3, 29}, {7, 39}, {30, 69},
		// Twelve is past the floor, but not a fifth of sixty nine.
		{11, 69},
	}
	at := 0
	for i, step := range steps {
		items := all[at : at+step.put]
		at += step.put
		if _, err := s.Put(ctx, sess("a"), items); err != nil {
			t.Fatal(err)
		}
		if got := seen(t, s); got != [2]int{step.want, step.want} {
			t.Fatalf("step %d: statistics show %v", i, got)
		}
	}
	if err := s.Replace(ctx, sess("b"), lines("y", 40)); err != nil {
		t.Fatal(err)
	}
	if got := seen(t, s); got != [2]int{120, 120} {
		t.Errorf("after a replace they show %v", got)
	}
	analyzed(t, scope)
}

// analyzed checks that the runs were timed apart from the writes.
func analyzed(t *testing.T, scope tally.TestScope) {
	t.Helper()
	names := slices.Collect(maps.Keys(scope.Snapshot().Histograms()))
	if !slices.Contains(names, "store.analyze+") ||
		slices.Contains(names, "store.put/store.analyze+") {
		t.Errorf("timed %q", names)
	}
}

// TestAWriteDoesNotWaitForStatistics holds the lock an analyze needs, so
// that one cannot finish, and writes and reads all the same.
//
//	tests: Store.Put, Store.After
//	behaviour: a write and a read return while an analyze cannot run
//	anti-test of: TestStatisticsFollowALoad
//	ft:id=karl.store.analyze.does_not_hold_up
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestAWriteDoesNotWaitForStatistics(t *testing.T) {
	t.Parallel()
	s, ctx, _ := analyzable(t)
	holder, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	hold(t, holder, `LOCK TABLE events IN SHARE UPDATE EXCLUSIVE MODE`)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := s.Put(ctx, sess("a"), lines("x", 20)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.After(ctx, 0, 99); err != nil || len(got) != 20 {
		t.Fatalf("read %d, %v", len(got), err)
	}
	hold(t, holder, `COMMIT`)
	if got := seen(t, s); got != [2]int{20, 20} {
		t.Errorf("once let go, statistics show %v", got)
	}
}

// TestANewStoreMeasuresAgainstWhatIsKnown opens a store on what another
// filled, as a second process would, and adds a little and then more.
//
//	tests: Store.freshen
//	behaviour: a new process analyzes only once a fair share is added
//	anti-test of: TestAWriteDoesNotWaitForStatistics
//	ft:id=karl.store.analyze.another_process
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestANewStoreMeasuresAgainstWhatIsKnown(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	all := lines("x", 124)
	first := eager(t, url)
	put(t, first, 100, sess("a"), all[:100]...)
	first.background.Wait()
	s := eager(t, url)
	put(t, s, 12, sess("a"), all[100:112]...)
	if got := seen(t, s); got != [2]int{100, 100} {
		t.Fatalf("a little more made statistics show %v", got)
	}
	put(t, s, 12, sess("a"), all[112:]...)
	if got := seen(t, s); got != [2]int{124, 124} {
		t.Errorf("a fifth more made statistics show %v", got)
	}
}
