// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package measure

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/uber-go/tally/v4"
)

// TestMain runs the tests beside a throwaway Postgres.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.measure.reporter.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated
//	ft:objective=none
//	added: 2026-12-22
func TestMain(m *testing.M) {
	stop := pgtest.Start()
	code := m.Run()
	stop()
	os.Exit(code)
}

// kept is a database of measurements and a reporter whose clock a test
// turns.
type kept struct {
	url string
	db  *DB
	r   *Reporter
	at  time.Time
}

// record opens an empty one.
func record(t *testing.T) *kept {
	t.Helper()
	k := &kept{url: pgtest.Database(t), at: base}
	db, err := Open(context.Background(), k.url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	k.db, k.r = db, NewReporter(db, func() time.Time { return k.at })
	return k
}

// tick moves the clock on and ticks.
func (k *kept) tick(t *testing.T, after time.Duration) {
	t.Helper()
	k.at = k.at.Add(after)
	if err := k.r.Tick(context.Background(), k.at); err != nil {
		t.Fatal(err)
	}
}

// stats reads everything.
func (k *kept) stats(t *testing.T) []Stat {
	t.Helper()
	got, err := k.db.Stats(context.Background(),
		base.Add(-100*24*time.Hour), base.Add(100*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// report sends a time of an operation, and a count of it.
func report(r *Reporter, took time.Duration, samples, rows int64) {
	r.ReportHistogramDurationSamples("made.up", nil, Buckets,
		0, took, samples)
	r.ReportCounter("made.up:rows", nil, rows)
}

// TestMinutesAreWrittenWhenDone reads back a minute's times and counts, the
// middle and the slow end, once the minute is over and not before.
//
//	tests: Reporter.ReportCounter, Reporter.Tick, DB.Stats
//	behaviour: a finished minute is written and read back as stats
//	ft:id=karl.measure.reporter.minute
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestMinutesAreWrittenWhenDone(t *testing.T) {
	t.Parallel()
	k := record(t)
	report(k.r, time.Millisecond, 60, 5)
	report(k.r, 10*time.Millisecond, 38, 2)
	report(k.r, time.Second, 2, 0)
	k.tick(t, 0)
	if got := k.stats(t); len(got) != 0 {
		t.Fatalf("the minute under way was written: %+v", got)
	}
	k.tick(t, time.Minute)
	got := k.stats(t)
	if len(got) != 1 || got[0].Name != "made.up" || got[0].Calls != 100 ||
		got[0].Median != time.Millisecond || got[0].Slow != time.Second ||
		got[0].Counts["rows"] != 7 {
		t.Fatalf("got %+v", got)
	}
}

// TestAScopeReachesTheDatabase runs an operation through a real scope, as a
// service would, and closes both.
//
//	tests: New, Reporter, Reporter.Close, DB.Stats
//	behaviour: what an operation reports to a scope is found in the tables
//	ft:id=karl.measure.reporter.scope
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-by=TestNothingIsGatheredWithout
//	added: 2026-12-22
func TestAScopeReachesTheDatabase(t *testing.T) {
	t.Parallel()
	k := record(t)
	scope, closer := tally.NewRootScope(
		tally.ScopeOptions{Reporter: k.r}, 0)
	g := New(Config{Scope: scope, Keep: k.r.Keep,
		Now: func() time.Time { return k.at }})
	ctx, m := Begin(With(context.Background(), g), "made.up")
	Tag(ctx, "platform", "codex")
	Stage(ctx, "part")()
	Add(ctx, "rows", 4)
	m.End(nil)
	scope.Timer("made.up/timer").Record(time.Millisecond)
	if c := k.r.Capabilities(); !c.Reporting() || !c.Tagging() {
		t.Error("the reporter does not report and tag")
	}
	g.Flush(k.at.Add(time.Hour))
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := k.r.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkScope(t, k)
}

// checkScope checks what TestAScopeReachesTheDatabase wrote.
func checkScope(t *testing.T, k *kept) {
	t.Helper()
	got := k.stats(t)
	if len(got) != 3 || got[0].Name != "made.up" ||
		got[0].Tags != "platform=codex" || got[0].Counts["rows"] != 4 ||
		got[1].Name != "made.up/part" || got[2].Median != time.Millisecond {
		t.Errorf("stats %+v", got)
	}
	slow, err := k.db.Slow(context.Background(), base, 5)
	if err != nil || len(slow) != 1 || slow[0].Tags["platform"] != "codex" {
		t.Errorf("slow %+v, %v", slow, err)
	}
}

// TestSlowStoriesAreKept reads them back, slowest first, whatever their
// notes hold.
//
//	tests: Reporter.Keep, DB.Slow, clean
//	behaviour: slow stories come back slowest first with notes cleaned
//	ft:id=karl.measure.reporter.slow
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSlowStoriesAreKept(t *testing.T) {
	t.Parallel()
	k := record(t)
	words := "a\x00b\xff" + strings.Repeat("c", 2*noteBytes)
	k.r.Keep(Story{Name: "old", At: base.Add(-time.Hour), Took: 9})
	k.r.Keep(Story{Name: "quick", At: base, Took: 1})
	k.r.Keep(Story{Name: "slow", At: base, Took: 2,
		Notes: map[string]string{"words": words}})
	k.tick(t, time.Minute)
	got, err := k.db.Slow(context.Background(), base, 9)
	if err != nil || len(got) != 2 || got[0].Name != "slow" {
		t.Fatalf("got %+v, %v", got, err)
	}
	note := got[0].Notes["words"]
	if !strings.HasPrefix(note, "a\ufffdb\ufffdc") || len(note) > 1010 {
		t.Errorf("note of %d begins %.12q", len(note), note)
	}
	pgtest.Execute(t, k.url, `UPDATE measure.slow SET story = '[]'`)
	if _, err := k.db.Slow(context.Background(), base, 9); err == nil {
		t.Error("a story that cannot be read was read")
	}
}

// TestWhatCannotBeHeldIsCounted drops what there is no room for, and says
// how much.
//
//	tests: Reporter.add, Reporter.Keep, Reporter.take
//	behaviour: beyond its bounds the reporter drops and counts
//	anti-test of: TestMinutesAreWrittenWhenDone
//	ft:id=karl.measure.reporter.dropped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestWhatCannotBeHeldIsCounted(t *testing.T) {
	t.Parallel()
	k := record(t)
	k.r.mostPoints, k.r.mostSlow = 1, 1
	k.r.ReportCounter("made.up:rows", nil, 3)
	k.r.ReportCounter("made.up:rows", nil, 4)
	k.r.ReportCounter("other:rows", nil, 5)
	k.r.Keep(Story{At: base})
	k.r.Keep(Story{At: base})
	k.tick(t, time.Minute)
	var lost int64
	const read = `SELECT sum(n) FROM measure.points WHERE name = $1`
	err := k.db.pool.QueryRow(context.Background(), read, dropped).
		Scan(&lost)
	if err != nil {
		k.tick(t, time.Minute)
		err = k.db.pool.QueryRow(context.Background(), read, dropped).
			Scan(&lost)
	}
	if err != nil || lost != 6 {
		t.Fatalf("lost %d, %v", lost, err)
	}
	// What was dropped has no times, and is listed all the same.
	got := k.stats(t)
	at := slices.IndexFunc(got, func(s Stat) bool {
		return s.Name == "measure"
	})
	if at < 0 || got[at].Calls != 0 || got[at].Counts["dropped"] != 6 {
		t.Errorf("stats do not say what was dropped: %+v", got)
	}
}

// TestAFailedWriteIsTriedAgain keeps what could not be written.
//
//	tests: Reporter.write, Reporter.restore
//	behaviour: rows and stories survive a failed write
//	ft:id=karl.measure.reporter.retry
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAFailedWriteIsTriedAgain(t *testing.T) {
	t.Parallel()
	k := record(t)
	k.tick(t, 0)
	report(k.r, time.Millisecond, 3, 1)
	k.r.Keep(Story{Name: "made.up", At: base})
	// The minutes are written before the stories, so losing the second
	// table fails a write half way through.
	for _, table := range []string{"points", "slow"} {
		pgtest.Execute(t, k.url,
			"ALTER TABLE measure."+table+" RENAME TO away")
		k.at = k.at.Add(time.Minute)
		if err := k.r.Tick(context.Background(), k.at); err == nil {
			t.Fatalf("a write without %s worked", table)
		}
		pgtest.Execute(t, k.url, "ALTER TABLE measure.away RENAME TO "+table)
		if got := k.stats(t); len(got) != 0 {
			t.Fatalf("half a write was kept: %+v", got)
		}
	}
	k.tick(t, time.Minute)
	got := k.stats(t)
	slow, err := k.db.Slow(context.Background(), base, 9)
	if len(got) != 1 || got[0].Calls != 3 || len(slow) != 1 || err != nil {
		t.Fatalf("stats %+v, slow %+v, %v", got, slow, err)
	}
}

// fixed is a sizer that says how many times it was asked.
func fixed(asked *int64) Sizer {
	return func(context.Context) (map[string]int64, error) {
		*asked++
		return map[string]int64{"events": *asked}, nil
	}
}

// TestSizesAreTaken measures each hour, and at once after much is stored.
//
//	tests: Reporter.Size, Reporter.Tick, DB.SizesAt
//	behaviour: sizes are taken hourly and after a large collection
//	ft:id=karl.measure.reporter.sizes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSizesAreTaken(t *testing.T) {
	t.Parallel()
	k := record(t)
	var asked int64
	k.r.Size(fixed(&asked))
	steps := []struct {
		after  time.Duration
		stored int64
		want   int64
	}{
		{0, 0, 1}, {time.Minute, 0, 1}, {time.Minute, large - 1, 1},
		{time.Minute, 1, 2}, {time.Minute, 0, 2}, {time.Hour, 0, 3},
	}
	for i, step := range steps {
		k.r.ReportCounter("store.put:added", nil, step.stored)
		k.r.ReportCounter("collect.source:added", nil, large)
		k.tick(t, step.after)
		got, err := k.db.SizesAt(context.Background(), k.at)
		if err != nil || got["events"] != step.want {
			t.Fatalf("step %d: %v, %v", i, got, err)
		}
	}
}

// rows counts the rows of times and counts, by the hour and by the minute.
func (k *kept) rows(t *testing.T) (hourly, minutes int) {
	t.Helper()
	const read = `SELECT count(*) FILTER (WHERE hourly),
		count(*) FILTER (WHERE NOT hourly) FROM measure.points`
	err := k.db.pool.QueryRow(context.Background(), read).
		Scan(&hourly, &minutes)
	if err != nil {
		t.Fatal(err)
	}
	return hourly, minutes
}

// TestOldMinutesBecomeHours rolls up what is more than thirty days old, and
// leaves what the figures say unchanged.
//
//	tests: Reporter.Tick, DB.roll
//	behaviour: old minute rows become hour rows with the same totals
//	ft:id=karl.measure.reporter.roll
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestOldMinutesBecomeHours(t *testing.T) {
	t.Parallel()
	k := record(t)
	for range 3 {
		report(k.r, time.Millisecond, 2, 1)
		k.tick(t, time.Minute)
	}
	report(k.r, time.Millisecond, 1, 1)
	k.tick(t, keepMinutes-time.Hour)
	if hourly, minutes := k.rows(t); hourly != 0 || minutes != 8 {
		t.Fatalf("too soon: %d hourly, %d minutes", hourly, minutes)
	}
	before := k.stats(t)
	k.tick(t, 25*time.Hour)
	if hourly, minutes := k.rows(t); hourly != 2 || minutes != 0 {
		t.Fatalf("%d hourly, %d minutes", hourly, minutes)
	}
	if after := k.stats(t); after[0].Calls != before[0].Calls ||
		after[0].Counts["rows"] != before[0].Counts["rows"] {
		t.Errorf("%+v became %+v", before, after)
	}
}

// TestRunTicksUntilTold runs on the ticks it is sent.
//
//	tests: Reporter.Run, Disk
//	behaviour: run ticks on each send and returns when closed or cancelled
//	ft:id=karl.measure.reporter.run
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestRunTicksUntilTold(t *testing.T) {
	t.Parallel()
	k := record(t)
	k.r.Size(Disk(t.TempDir()))
	k.r.Size(Disk("/no/such/place"))
	ticks := make(chan time.Time, 1)
	ticks <- base
	close(ticks)
	k.r.Run(context.Background(), ticks)
	got, err := k.db.SizesAt(context.Background(), base)
	if err != nil || got["disk.free"] <= 0 ||
		got["disk.total"] < got["disk.free"] {
		t.Fatalf("sizes %v, %v", got, err)
	}
	if held := k.r.held.points; len(held) != 1 {
		t.Errorf("the failed sizer was not counted: %v", held)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	k.r.Run(ctx, make(chan time.Time))
}

// TestOpenAtOnceAndAgain opens one database from two places, and again.
//
//	tests: Open, migrate
//	behaviour: the schema is made once however many open it
//	ft:id=karl.measure.reporter.open
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;race-safe
//	ft:objective=none
//	added: 2026-12-22
func TestOpenAtOnceAndAgain(t *testing.T) {
	t.Parallel()
	url := pgtest.Database(t)
	done := make(chan error, 3)
	for range 3 {
		go func() {
			db, err := Open(context.Background(), url)
			if err == nil {
				db.Close()
			}
			done <- err
		}()
	}
	for range 3 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// refused are ways a database cannot be opened.
func refused(t *testing.T) []string {
	newer := pgtest.Database(t)
	db, err := Open(context.Background(), newer)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	pgtest.Execute(t, newer, "INSERT INTO measure.version VALUES (99)")
	// Its own version table and first table are taken by others.
	taken := []string{pgtest.Database(t), pgtest.Database(t)}
	for i, sql := range []string{
		"CREATE TABLE measure.version (other int)",
		"CREATE TABLE measure.points (other int)",
	} {
		pgtest.Execute(t, taken[i], "CREATE SCHEMA measure; "+sql)
	}
	sealed := pgtest.Database(t) + "&default_transaction_read_only=on"
	return append(taken, newer, sealed, "postgres://[",
		pgtest.Database(t)+"&port=1")
}

// TestOpenRefuses fails on a newer schema, a bad url and no server, and the
// reads and writes of a closed database fail.
//
//	tests: Open, DB.Stats, DB.Slow, DB.SizesAt
//	behaviour: what cannot be opened or read is an error
//	anti-test of: TestOpenAtOnceAndAgain
//	ft:id=karl.measure.reporter.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestOpenRefuses(t *testing.T) {
	t.Parallel()
	for _, url := range refused(t) {
		if db, err := Open(context.Background(), url); err == nil {
			db.Close()
			t.Errorf("%s was opened", url)
		}
	}
	k := record(t)
	k.db.Close()
	ctx := context.Background()
	_, one := k.db.Stats(ctx, base, base)
	_, two := k.db.Slow(ctx, base, 1)
	_, three := k.db.SizesAt(ctx, base)
	report(k.r, time.Millisecond, 1, 1)
	errs := []error{one, two, three, k.r.Tick(ctx, base.Add(time.Hour)),
		k.r.Close(ctx)}
	if slices.Contains(errs, nil) {
		t.Errorf("a closed database gave %v", errs)
	}
}

// TestWhatCannotBePutBackIsCounted returns a failed write's points to a
// reporter with room for only one of them.
//
//	tests: Reporter.restore
//	behaviour: counts as dropped what there is no room to put back
//	ft:id=karl.measure.reporter.no_room_to_put_back
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestWhatCannotBePutBackIsCounted(t *testing.T) {
	t.Parallel()
	r := NewReporter(nil, nil)
	r.mostPoints = 1
	r.restore(held{points: map[point]int64{
		{at: base, name: "one"}: 2, {at: base, name: "two"}: 3,
	}})
	var back int64
	for _, n := range r.held.points {
		back += n
	}
	if len(r.held.points) != 1 || back+r.lost != 5 {
		t.Errorf("put back %v, lost %d", r.held.points, r.lost)
	}
}

// TestLaterWaitsForTheDatabase names a database that is not there yet,
// and writes once it is.
//
//	tests: Later, Reporter.Write
//	behaviour: keeps what is measured until the database can take it
//	ft:id=karl.measure.reporter.later
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestLaterWaitsForTheDatabase(t *testing.T) {
	t.Parallel()
	url := pgtest.Database(t)
	db, err := Later(url + "&default_transaction_read_only=on")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	r := NewReporter(db, func() time.Time { return base })
	report(r, time.Millisecond, 3, 1)
	ctx := context.Background()
	if err := r.Write(ctx); err == nil {
		t.Fatal("wrote to a database that takes no writes")
	}
	if _, err := db.Slow(ctx, base, 1); err == nil {
		t.Fatal("read a schema that was never made")
	}
	pgtest.Execute(t, url, `CREATE TABLE ready (n int)`)
	open, err := Later(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(open.Close)
	r.db = open
	got, err := open.Stats(ctx, base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil || len(got) != 0 {
		t.Fatalf("a new schema gave %+v, %v", got, err)
	}
	if err := r.Write(ctx); err != nil {
		t.Fatal(err)
	}
	got, err = open.Stats(ctx, base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil || len(got) != 1 || got[0].Calls != 3 {
		t.Errorf("after the write %+v, %v", got, err)
	}
	if _, err := Later("postgres://["); err == nil {
		t.Error("a url that is none was taken")
	}
}

// TestACountThatIsNotKarlsHasNoTime reports a counter named as puzzlemouth
// names its own, with no colon.
//
//	tests: DB.Stats
//	behaviour: does not take a count under a plain name for a time
//	ft:id=karl.measure.reporter.foreign_count
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestACountThatIsNotKarlsHasNoTime(t *testing.T) {
	t.Parallel()
	k := record(t)
	k.r.ReportCounter("control_requests", nil, 2)
	k.tick(t, time.Minute)
	if got := k.stats(t); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}
