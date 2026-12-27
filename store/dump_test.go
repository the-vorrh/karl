// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// dumpedRows is everything a store dumps.
func dumpedRows(t *testing.T, s *Store) []Row {
	t.Helper()
	var all []Row
	err := s.Dump(context.Background(), func(r Row) error {
		all = append(all, r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// given gives rows as a backup read does, and then an error if there is one.
func given(rows []Row, then error) iter.Seq2[Row, error] {
	return func(yield func(Row, error) bool) {
		for _, r := range rows {
			if !yield(r, nil) {
				return
			}
		}
		if then != nil {
			yield(nil, then)
		}
	}
}

// told is rows as text, with what their pointers point to.
func told(rows []Row) []string {
	var all []string
	for _, r := range rows {
		if e, ok := r.(*EventRow); ok {
			c, starts, role := *e, BlockRow{}, int32(-1)
			if c.Starts != nil {
				starts, c.Starts = *c.Starts, nil
			}
			if c.Role != nil {
				role, c.Role = *c.Role, nil
			}
			r = &c
			all = append(all, fmt.Sprint(starts, role))
		}
		if s, ok := r.(*SessionRow); ok {
			c := *s
			all = append(all, fmt.Sprint(c.First, c.Last))
			c.First, c.Last = nil, nil
			r = &c
		}
		all = append(all, fmt.Sprintf("%+v", r))
	}
	return all
}

// filled is a store with two sessions that share events, large ones among
// them, a name, a mark and enough bytes that a load copies more than once.
func filled(t *testing.T) (*Store, string) {
	t.Helper()
	url := pgtest.Fresh(t)
	s := open(t, url)
	ctx := context.Background()
	user := vulturev1.Role_ROLE_USER
	long := strings.Repeat("a long one ", 100_000)
	items := lines("a", 30)
	for i := range 5 {
		items = append(items, eventAt(fmt.Sprint("long", i), 40+i,
			said(fmt.Sprint(i, long), user, 40+i)))
	}
	put(t, s, 35, sess("a"), items...)
	put(t, s, 3, sub("b", "id-a"), append(items[:3:3], lines("b", 3)...)...)
	put(t, s, 1, sess("a"), named("named", 50, "made"))
	if err := s.SetMark(ctx, "made\x00source", "1"); err != nil {
		t.Fatal(err)
	}
	return s, url
}

// TestWhatIsDumpedLoads dumps a store, loads it into an empty one and dumps
// that.
//
//	tests: Store.Dump, Store.Load
//	behaviour: a loaded store dumps what the first did, and writes on
//	ft:id=karl.store.dump.loads
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestWhatIsDumpedLoads(t *testing.T) {
	t.Parallel()
	s, _ := filled(t)
	was := dumpedRows(t, s)
	into := open(t, pgtest.Fresh(t))
	got, err := into.Load(context.Background(), given(was, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Loaded{Sessions: 2, Events: 39, Places: 42, Names: 1, Marks: 1}
	if got != want {
		t.Error(got)
	}
	if now := dumpedRows(t, into); !slices.Equal(told(now), told(was)) {
		t.Errorf("dumps %d rows that differ from the %d", len(now),
			len(was))
	}
	// New events and sessions take numbers past those loaded.
	put(t, into, 1, sess("a"), lines("a", 31)...)
	put(t, into, 2, sess("c"), lines("c", 2)...)
}

// TestALoadThatFailsKeepsNothing loads over what is there, rows that end in
// an error, rows out of order and rows Postgres will not take.
//
//	tests: Store.Load, empty, loading.event, loading.copy
//	behaviour: a load that fails says why and leaves the database empty
//	anti-test of: TestWhatIsDumpedLoads
//	ft:id=karl.store.dump.load_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestALoadThatFailsKeepsNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := filled(t)
	was := dumpedRows(t, s)
	if _, err := s.Load(ctx, given(was, nil)); !errors.Is(err,
		ErrNotEmpty) {
		t.Error("loaded over a store:", err)
	}
	into := open(t, pgtest.Fresh(t))
	cut := errors.New("made up")
	var headless []Row
	for _, r := range was {
		if e, ok := r.(*EventRow); ok {
			c := *e
			c.Starts = nil
			r = &c
		}
		headless = append(headless, r)
	}
	for what, c := range map[string]struct {
		rows iter.Seq2[Row, error]
		want error
	}{
		"cut":      {given(was, cut), cut},
		"no block": {given(headless, nil), errNoBlock},
		"twice":    {given(append(was[:1:1], was...), nil), nil},
	} {
		got, err := into.Load(ctx, c.rows)
		if err == nil || c.want != nil && !errors.Is(err, c.want) ||
			got != (Loaded{}) {
			t.Error(what, got, err)
		}
		if left := dumpedRows(t, into); len(left) != 0 {
			t.Error(what, "left", len(left), "rows")
		}
	}
}

// TestEventsAreLaidInBlocksThatHoldThem loads events said to begin no
// run of their own, more of them than a block holds.
//
//	tests: loading.event, loading.seal
//	behaviour: a run too long for a block is laid in several
//	ft:id=karl.store.dump.blocks
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestALoadThatFailsKeepsNothing
//	added: 2026-12-23
func TestEventsAreLaidInBlocksThatHoldThem(t *testing.T) {
	t.Parallel()
	s, _ := filled(t)
	was := dumpedRows(t, s)
	var first bool
	for i, r := range was {
		if e, ok := r.(*EventRow); ok {
			c := *e
			if first {
				c.Starts = nil
			}
			was[i], first = &c, true
		}
	}
	// And more rows than are held at once, which are copied in as they
	// come.
	for i := range loadRows + 1 {
		was = append(was, &MarkRow{Source: fmt.Appendf(nil, "%d", i),
			Mark: []byte("made")})
	}
	url := pgtest.Fresh(t)
	into := open(t, url)
	if _, err := into.Load(context.Background(), given(was, nil)); err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 39)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	a, err := s.Get(context.Background(), ids)
	b, bad := into.Get(context.Background(), ids)
	if err != nil || bad != nil || len(a) != len(b) {
		t.Fatal(err, bad, len(a), len(b))
	}
	for i := range a {
		if !proto.Equal(a[i].Event, b[i].Event) {
			t.Error("event", a[i].ID, "differs")
		}
	}
}

// TestWhatCannotBeReadIsDumpedAsLost damages a block and takes one away,
// and loads what is dumped.
//
//	tests: Store.Dump, reading.fill, opened, Store.Load
//	behaviour: events that cannot be read are lost, here and once loaded
//	ft:id=karl.store.dump.lost
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestWhatIsDumpedLoads
//	added: 2026-12-23
func TestWhatCannotBeReadIsDumpedAsLost(t *testing.T) {
	t.Parallel()
	s, url := filled(t)
	pgtest.Execute(t, url, `UPDATE blocks SET size = size + 1 WHERE id = 1;
		DELETE FROM blocks WHERE id = 2;
		UPDATE events SET length = 1 << 30 WHERE id = 35`)
	lost := func(rows []Row) (n int) {
		for _, r := range rows {
			if e, ok := r.(*EventRow); ok && e.Lost {
				n++
			}
		}
		return n
	}
	was := dumpedRows(t, s)
	into := open(t, pgtest.Fresh(t))
	got, err := into.Load(context.Background(), given(was, nil))
	if err != nil || got.Lost == 0 || got.Lost != lost(was) {
		t.Fatal(got, err, lost(was))
	}
	if now := lost(dumpedRows(t, into)); now != got.Lost {
		t.Error("lost", now, "of", got.Lost)
	}
	_, err = into.Get(context.Background(), []int64{35})
	if !errors.Is(err, ErrDamaged) {
		t.Error("a lost event reads as", err)
	}
}

// TestADumpOrLoadThatMeetsAFaultSaysSo ends a dump from outside, and takes
// each table away.
//
//	tests: Store.Dump, Store.Load
//	behaviour: an error from the reader or the database is returned
//	anti-test of: TestWhatIsDumpedLoads
//	ft:id=karl.store.dump.faults
//	ft:role=correctness
//	ft:inputs=table
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestADumpOrLoadThatMeetsAFaultSaysSo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := filled(t)
	stop := errors.New("made up")
	for of := range []string{"session", "event", "name", "mark"} {
		err := s.Dump(ctx, func(r Row) error {
			sorts := map[string]int{"*store.SessionRow": 0,
				"*store.EventRow": 1, "*store.NameRow": 2,
				"*store.MarkRow": 3}
			if sorts[fmt.Sprintf("%T", r)] == of {
				return stop
			}
			return nil
		})
		if !errors.Is(err, stop) {
			t.Error(of, err)
		}
	}
	for _, table := range []string{"sessions", "events", "places",
		"blocks", "names", "marks", "counts"} {
		s, url := filled(t)
		rows := dumpedRows(t, s)
		into := pgtest.Fresh(t)
		empty := open(t, into)
		drop := "DROP TABLE " + table + " CASCADE"
		pgtest.Execute(t, url, drop)
		pgtest.Execute(t, into, drop)
		err := s.Dump(ctx, func(Row) error { return nil })
		if (err == nil) != (table == "counts") {
			t.Error(table, "dump:", err)
		}
		if _, err := empty.Load(ctx, given(rows, nil)); err == nil {
			t.Error(table, "loaded without it")
		}
	}
}

// TestADumpHoldsUpNoWriter writes while a dump is being made.
//
//	tests: Store.Dump
//	behaviour: a write goes on during a dump, which does not show it
//	ft:id=karl.store.dump.beside_writes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestWhatIsDumpedLoads
//	added: 2026-12-23
func TestADumpHoldsUpNoWriter(t *testing.T) {
	t.Parallel()
	s, _ := filled(t)
	before := len(dumpedRows(t, s))
	n := 0
	err := s.Dump(context.Background(), func(Row) error {
		// After the first row the picture is taken.
		if n++; n == 1 {
			put(t, s, 2, sess("c"), lines("c", 2)...)
		}
		return nil
	})
	if err != nil || n != before {
		t.Error(err, "gave", n, "rows of", before)
	}
}
