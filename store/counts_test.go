// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"pgregory.net/rapid"
)

// midnight starts the day the made up times are about.
var midnight = time.Date(2001, 2, 3, 0, 0, 0, 0, time.UTC)

// moments are times on, either side of and well away from midnights, and
// the zero time.
var moments = []time.Time{
	{}, midnight.Add(-time.Microsecond), midnight,
	midnight.Add(time.Microsecond), midnight.Add(12 * time.Hour),
	midnight.Add(24*time.Hour - time.Microsecond),
	midnight.Add(24 * time.Hour), midnight.AddDate(0, 1, 0),
	midnight.AddDate(0, 2, 0).Add(time.Hour),
}

// pooled are the sessions written to: two of one platform, one of another,
// and a subagent of the first.
func pooled() []stream.Session {
	other := sess("c")
	other.Platform = "codex"
	return []stream.Session{sess("a"), sess("b"), other, sub("d", "id-a")}
}

// shared is one of a small pool of events, the same wherever it is held, so
// that sessions come to hold the same ones as forks do.
func shared(n int) stream.Item {
	in := worldItem(n, n+1)
	in.Key = keyed(fmt.Sprint("p", n))
	in.Time = moments[n%len(moments)]
	return in
}

// drawnFor draws some of the pool for one session, with a name among them now
// and then.
func drawnFor(r *rapid.T) []stream.Item {
	picked := rapid.SliceOfNDistinct(rapid.IntRange(0, 17), 0, 8,
		rapid.ID[int]).Draw(r, "events")
	var items []stream.Item
	for _, n := range picked {
		items = append(items, shared(n))
	}
	name := rapid.SampledFrom([]string{"", "ada", "bo"}).Draw(r, "name")
	if rapid.Bool().Draw(r, "named") {
		at := rapid.IntRange(1, 90).Draw(r, "at")
		key := fmt.Sprint("name ", name, at)
		items = append(items, named(key, at, name))
	}
	return items
}

// write makes one drawn change: a put, or a replace which may also give an
// event a new time, as long as no other session holds it.
func write(t *testing.T, r *rapid.T, s *Store) {
	to := rapid.SampledFrom(pooled()).Draw(r, "session")
	items := drawnFor(r)
	if rapid.Bool().Draw(r, "put") {
		if _, err := s.Put(t.Context(), to, items); err != nil {
			r.Fatal(err)
		}
		return
	}
	if len(items) > 0 && rapid.Bool().Draw(r, "moved") {
		items[0].Time = rapid.SampledFrom(moments).Draw(r, "to")
	}
	err := s.Replace(t.Context(), to, items)
	if err != nil && !errors.Is(err, ErrShared) {
		r.Fatal(err)
	}
}

// rowsOf are the rows of a select of counts, as text, in order.
func rowsOf(t testing.TB, s *Store, sql string) []string {
	t.Helper()
	wrapped := "SELECT each::text FROM (" + sql + ") AS each ORDER BY 1"
	rows, err := s.pool.Query(context.Background(), wrapped)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		all = append(all, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return all
}

// kept is the counts as they stand.
const kept = `SELECT * FROM counts WHERE n <> 0`

// agreed checks the counts against counting afresh.
func agreed(t testing.TB, s *Store) {
	t.Helper()
	got, want := rowsOf(t, s, kept), rowsOf(t, s, recounted)
	if !slices.Equal(got, want) {
		t.Fatalf("counts are\n%s\nand should be\n%s",
			strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// between draws a span whose times fall on and about midnights.
func between(r *rapid.T) stream.Span {
	whos := []stream.Who{{Session: "a"}, {Session: "d"}, {Name: "ada"},
		{Name: "bo"}, {Session: "none"}}
	span := stream.Span{Who: some(r, "who", whos),
		Subs:  rapid.Bool().Draw(r, "subs"),
		Kinds: some(r, "kinds", worldKinds),
		Roles: some(r, "roles", worldRoles),
		From:  rapid.SampledFrom(moments).Draw(r, "from"),
		To:    rapid.SampledFrom(moments).Draw(r, "until"),
	}
	return span
}

// answered checks a span's tally against counting its events one by one.
func answered(t *testing.T, r *rapid.T, s *Store, span stream.Span) {
	limit := rapid.IntRange(0, 6).Draw(r, "limit")
	rows, got := latestOf(t, s, span, limit)
	whole := spanned(t, s, span)
	if last := backwards(whole, limit); !slices.Equal(names(rows), last) {
		r.Fatalf("span %+v: got %q, want %q", span, names(rows), last)
	}
	want := tallyByHand(whole, followedKeys(t, s, span))
	want.Undated = undatedByHand(t, s, span)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		r.Fatalf("span %+v: tally %v, want %v", span, got, want)
	}
}

// TestCountsFollowEveryWrite makes puts, replaces, renames and forks, and
// after each has the counts equal to counting afresh.
//
//	tests: Store.Put, Store.Replace, Store.Latest
//	behaviour: keeps counts and tallies equal to counting, after any writes
//	ft:id=karl.store.counts.follow_every_write
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestCountsFollowEveryWrite(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(r *rapid.T) {
		s := open(t, pgtest.Fresh(t))
		defer s.Close()
		for range rapid.IntRange(1, 6).Draw(r, "writes") {
			write(t, r, s)
			agreed(t, s)
		}
		for range 3 {
			answered(t, r, s, between(r))
		}
	})
}

// TestCountsOfAFullStore brings a store that already has events up to date,
// as opening one made before the counts does.
//
//	tests: Open
//	behaviour: counts what is stored already when the counts are first made
//	ft:id=karl.store.counts.of_a_full_store
//	ft:role=correctness
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestCountsFollowEveryWrite
//	added: 2026-12-23
func TestCountsOfAFullStore(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	fillWorld(t, s, 1)
	want := rowsOf(t, s, kept)
	pgtest.Execute(t, url, `DROP TABLE counts, reaches, reach_lines;
		DELETE FROM schema_version WHERE version >= 2`)
	again := open(t, url)
	agreed(t, again)
	if got := rowsOf(t, again, kept); len(got) == 0 ||
		!slices.Equal(got, want) {
		t.Fatalf("got %d rows, had %d", len(got), len(want))
	}
}

// days fills the tables with an event every five minutes for ten weeks.
const days = `
INSERT INTO sessions (key, platform, native, parent, about, about_title)
SELECT convert_to('s' || i, 'UTF8'), 'claude', '', '', '', ''
FROM generate_series(1, 200) i;
INSERT INTO events (ref, at, kind, role, medium, block, start, length)
SELECT substring(sha256(convert_to('e' || i, 'UTF8')) from 1 for 16),
	timestamptz '2001-02-03 00:00Z' + i * interval '5 minutes', 102, 1,
	'', 1, 0, 0
FROM generate_series(0, 19999) i;
INSERT INTO places (event, sid, position, line)
SELECT id, 1 + id / 100, id, id FROM events;
INSERT INTO counts ` + recounted + `;
ANALYZE sessions, events, places, counts;`

// touched is what one tally read of a table.
type touched struct{ scans, rows int64 }

// since is what was read after an earlier look.
func (now touched) since(before touched) touched {
	return touched{now.scans - before.scans, now.rows - before.rows}
}

// stats is what the transaction's connection has read of a table.
func stats(t *testing.T, tx pgx.Tx, table string) (got touched) {
	t.Helper()
	const count = `SELECT seq_scan + coalesce(idx_scan, 0),
		seq_tup_read + coalesce(idx_tup_fetch, 0)
		FROM pg_stat_xact_user_tables WHERE relid = $1::text::regclass`
	err := tx.QueryRow(t.Context(), count, table).Scan(
		&got.scans, &got.rows)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// read says what tallying a span read of events and of places.

func read(t *testing.T, s *Store, span stream.Span) (touched, touched, int) {
	t.Helper()
	ctx := t.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	sc, err := follow(ctx, tx, span)
	if err != nil {
		t.Fatal(err)
	}
	// The server may still hold counts of what this connection did before.
	events, places := stats(t, tx, "events"), stats(t, tx, "places")
	r, err := sc.reckon(ctx, tx, span)
	if err != nil {
		t.Fatal(err)
	}
	got, err := sc.tally(ctx, tx, span, r)
	if err != nil {
		t.Fatal(err)
	}

	events = stats(t, tx, "events").since(events)
	places = stats(t, tx, "places").since(places)
	total := 0
	for _, c := range got.Months {
		total += c.N
	}
	return events, places, total
}

// TestTallyReadsNoMoreThanItMust tallies a long span of whole days without
// touching an event, and one that starts and ends part way through a day by
// reading only those two days.
//
//	tests: scope.tally
//	behaviour: reads events only for the part days at a span's ends
//	ft:id=karl.store.counts.reads_no_more_than_it_must
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestTallyReadsNoMoreThanItMust(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	pgtest.Execute(t, url, days)
	user := []vulturev1.Role{vulturev1.Role_ROLE_USER}
	whole := stream.Span{From: midnight.AddDate(0, 0, 1), Roles: user}
	events, places, total := read(t, s, whole)
	if events.scans != 0 || places.scans != 0 || total != 20000-288 {
		t.Errorf("whole days: %+v %+v, %d", events, places, total)
	}
	part := stream.Span{
		From: midnight.AddDate(0, 0, 1).Add(18 * time.Hour),
		To:   midnight.AddDate(0, 0, 60).Add(6 * time.Hour),
	}
	events, _, total = read(t, s, part)
	// Six hours at twelve events an hour, at each end.
	const ends = 2 * 6 * 12
	if events.rows == 0 || events.rows > 2*ends || total != 58*288+ends {
		t.Errorf("part days: %+v, %d", events, total)
	}
}

// crowded gives one event to many sessions, as a history taken up again and
// again does.
const crowded = `
INSERT INTO sessions (key, platform, native, parent, about, about_title)
SELECT convert_to('many' || i, 'UTF8'), 'claude', '', '', '', ''
FROM generate_series(1, 2000) i;
INSERT INTO places (event, sid, position, line)
SELECT events.id, sessions.sid, 1, 1 FROM events, sessions
WHERE sessions.key >= 'many';
DELETE FROM counts;
INSERT INTO counts ` + recounted

// TestCountsOfAWidelyHeldEvent keeps counting an event that more sessions
// hold than an index entry could list.
//
//	tests: Store.Put, Store.Latest
//	behaviour: counts an event that thousands of sessions hold
//	ft:id=karl.store.counts.of_a_widely_held_event
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestCountsFollowEveryWrite
//	added: 2026-12-23
func TestCountsOfAWidelyHeldEvent(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	put(t, s, 1, sess("a"), item("x", 1))
	pgtest.Execute(t, url, crowded)
	put(t, s, 0, sess("one more"), item("x", 1))
	agreed(t, s)
	_, got := latestOf(t, s, stream.Span{}, 0)
	want := []Count{{"claude", 1}}
	if !slices.Equal(got.Platforms, want) {
		t.Errorf("tally %v", got)
	}
	// A name on many sessions, though not on the first that holds it.
	pgtest.Execute(t, url, `UPDATE sessions SET called = 'ada'::bytea
		WHERE sid BETWEEN 10 AND 30`)
	_, got = latestOf(t, s, stream.Span{Who: called("ada")}, 0)
	if !slices.Equal(got.Platforms, want) {
		t.Errorf("by name, tally %v", got)
	}
}

// TestLatestReadsNoFurtherBackThanItMust gives the last few events of a
// name whose work is all old and large, without reading it all or what came
// after it.
//
//	tests: Store.latest
//	behaviour: reads only recent events for the latest of a busy name
//	ft:id=karl.store.counts.latest_reads_no_further_back
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestLatestReadsNoFurtherBackThanItMust(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	pgtest.Execute(t, url, days)
	pgtest.Execute(t, url, `UPDATE sessions SET called = 'ada'::bytea
		WHERE sid <= 100; ANALYZE sessions`)
	ctx := t.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	before := stats(t, tx, "events")
	span := stream.Span{Who: called("ada")}
	got, _, _, err := s.latest(ctx, tx, span, 5)
	// The rows have no blocks behind them, which is damage and no matter.
	if err != nil {
		t.Fatal(err)
	}
	read := stats(t, tx, "events").since(before)
	// The older half of twenty thousand are the name's, and a day holds
	// under 300.

	if read.rows == 0 || read.rows > 2000 {
		t.Errorf("read %+v for %d of them", read, len(got))
	}
	// A plan that gathers all a name's events needs the lower bound too.
	if from := lowest(t, tx, span, 5); from.Before(midnight.AddDate(0, 0, 34)) {
		t.Error("the rows are looked for as far back as", from)
	}

}

// TestLatestFindsWhatIsInTheLastPartDay has a span end part way through a
// day, with events in that part and in a whole day before.
//
//	tests: Store.Latest
//	behaviour: gives the events of a span's last part day first
//	ft:id=karl.store.counts.latest_finds_the_last_part_day
//	ft:role=regression
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestLatestReadsNoFurtherBackThanItMust
//	added: 2026-12-23
func TestLatestFindsWhatIsInTheLastPartDay(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	old, late := item("old", 1), item("late", 2)
	old.Time = midnight.Add(time.Hour)
	late.Time = midnight.AddDate(0, 0, 3).Add(time.Hour)
	put(t, s, 2, sess("a"), old, late)
	span := stream.Span{To: midnight.AddDate(0, 0, 3).Add(2 * time.Hour)}
	got, _ := latestOf(t, s, span, 1)
	keys(t, got, "late")
}

// lowest is the time from which latest would look for a span's last events.
func lowest(t testing.TB, tx pgx.Tx, span stream.Span, limit int) time.Time {
	t.Helper()
	ctx := context.Background()
	sc, err := follow(ctx, tx, span)
	if err != nil {
		t.Fatal(err)
	}
	r, err := sc.reckon(ctx, tx, span)
	if err != nil {
		t.Fatal(err)
	}
	near, err := sc.narrowed(ctx, tx, span, r, limit)
	if err != nil {
		t.Fatal(err)
	}
	return near.From
}
