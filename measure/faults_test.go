// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package measure

import (
	"context"
	"math"
	"syscall"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
)

// TestMiddlesAndSlowEndsAreTheRightOnes reads the middle of four times and
// the slow end of a hundred.
//
//	tests: stats.done, within
//	behaviour: the middle is the lower of two, and one in a hundred is past
//	the slow end
//	ft:id=karl.measure.read.ranks
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestMinutesAreWrittenWhenDone
//	added: 2026-12-23
func TestMiddlesAndSlowEndsAreTheRightOnes(t *testing.T) {
	t.Parallel()
	var s stats
	for _, le := range []int64{10, 20, 30, 40} {
		s.row("four", "", le, 1)
	}
	s.row("hundred", "", 10, 99)
	s.row("hundred", "", 1000, 1)
	got := s.done()
	if got[0].Median != 20*time.Microsecond ||
		got[1].Slow != 10*time.Microsecond {
		t.Error(got)
	}
}

// TestEachThingIsCountedOnce takes a timer, and drops one count for want of
// room.
//
//	tests: Reporter.ReportTimer, Reporter.take
//	behaviour: counts a time once, and tells of one dropped count once
//	ft:id=karl.measure.reporter.once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestMinutesAreWrittenWhenDone
//	added: 2026-12-23
func TestEachThingIsCountedOnce(t *testing.T) {
	t.Parallel()
	r := NewReporter(nil, func() time.Time { return base })
	r.mostPoints = 1
	r.ReportTimer("made.up", nil, time.Second)
	r.ReportCounter("made.up:rows", nil, 1)
	after := base.Add(time.Hour)
	first, second := r.take(after), r.take(after)
	took := point{base.Truncate(time.Minute), "made.up", "", 1_000_000}
	gone := point{at: base.Truncate(time.Minute), name: dropped}
	if first.points[took] != 1 || first.points[gone] != 1 ||
		len(second.points) != 0 {
		t.Error(first.points, "and then", second.points)
	}
}

// TestAFailedTickIsCountedOnce ticks a reporter whose database is not there.
//
//	tests: Reporter.Run
//	behaviour: counts one failure for one tick that could not write
//	ft:id=karl.measure.tick.failed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestRunTicksUntilTold
//	added: 2026-12-23
func TestAFailedTickIsCountedOnce(t *testing.T) {
	t.Parallel()
	db, err := Later("postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := NewReporter(db, func() time.Time { return base })
	ticks := make(chan time.Time, 1)
	ticks <- base
	close(ticks)
	r.Run(context.Background(), ticks)
	failed := point{at: base.Truncate(time.Minute), name: "measure:failed"}
	if r.held.points[failed] != 1 {
		t.Error(r.held.points)
	}
}

// TestASchemaIsAskedForUntilMade fails to make the schema and tries again,
// and keeps a slow story that has no counts beside it.
//
//	tests: DB.prepare, Reporter.write, DB.Slow
//	behaviour: makes the schema at the first chance, writes a story alone,
//	and gives no story when none is asked for
//	ft:id=karl.measure.db.tried_again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated
//	ft:objective=none
//	anti-test of: TestOpenAtOnceAndAgain
//	added: 2026-12-23
func TestASchemaIsAskedForUntilMade(t *testing.T) {
	db, err := Later(pgtest.Database(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := NewReporter(db, func() time.Time { return base })
	r.Keep(Story{Name: "made.up", At: base, Took: time.Hour})
	ctx := context.Background()
	over, cancel := context.WithCancel(ctx)
	cancel()
	if err := r.Write(over); err == nil {
		t.Fatal("wrote after its context ended")
	}
	if err := r.Write(ctx); err != nil {
		t.Fatal(err)
	}
	all, err := db.Slow(ctx, base, 5)
	none, bad := db.Slow(ctx, base, 0)
	if err != nil || bad != nil || len(all) != 1 || len(none) != 0 {
		t.Error(all, none, err, bad)
	}
}

// TestANewerSchemaIsLeftAlone meets a database that a later karl made.
//
//	tests: DB.write, DB.sizes, DB.roll, DB.Stats
//	behaviour: neither writes nor reads a schema newer than it knows
//	ft:id=karl.measure.db.newer
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated
//	ft:objective=none
//	anti-test of: TestOpenAtOnceAndAgain
//	added: 2026-12-23
func TestANewerSchemaIsLeftAlone(t *testing.T) {
	k := record(t)
	pgtest.Execute(t, k.url, "INSERT INTO measure.version VALUES (99)")
	db, err := Later(k.url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	_, read := db.Stats(ctx, base, base)
	for what, err := range map[string]error{
		"write": db.write(ctx, held{}), "read": read,
		"sizes": db.sizes(ctx, base, nil), "roll": db.roll(ctx, base),
	} {
		if err == nil {
			t.Error(what, "went ahead")
		}
	}
}

// TestAStatementThatFailsIsReported spoils the tables one way after another.
//
//	tests: DB.Stats, DB.SizesAt, DB.sizes, DB.roll, Reporter.Tick
//	behaviour: returns the failure of a read or a write, and rolls up again
//	at the next tick
//	ft:id=karl.measure.db.fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated
//	ft:objective=none
//	anti-test of: TestOldMinutesBecomeHours
//	added: 2026-12-23
func TestAStatementThatFailsIsReported(t *testing.T) {
	k := record(t)
	ctx := context.Background()
	// Two counts that together are more than can be held.
	for range 2 {
		pgtest.Execute(t, k.url, "INSERT INTO measure.points (at, name, "+
			"tags, le, n) VALUES ('2001-02-03', 'x', '', 1, "+
			"9223372036854775807)")
	}
	if _, err := k.db.Stats(ctx, time.Unix(0, 0),
		time.Unix(math.MaxInt32, 0)); err == nil {
		t.Error("read more than can be held")
	}
	pgtest.Execute(t, k.url, "ALTER TABLE measure.sizes "+
		"ALTER COLUMN n DROP NOT NULL; INSERT INTO measure.sizes "+
		"(at, what, n) VALUES ('2001-02-03', 'x', NULL)")
	if _, err := k.db.SizesAt(ctx, time.Now()); err == nil {
		t.Error("read a size that is none")
	}
	pgtest.Execute(t, k.url, "DROP TABLE measure.points")
	for range 2 {
		if err := k.r.Tick(ctx, base); err == nil {
			t.Error("a roll up that failed was passed over")
		}
	}
	pgtest.Execute(t, k.url, "DROP TABLE measure.sizes")
	if err := k.db.sizes(ctx, base, map[string]int64{"x": 1}); err == nil {
		t.Error("sizes that were not stored were passed over")
	}
}

// TestTheDiskIsMeasuredInBytes compares with what the system says.
//
//	tests: Disk
//	behaviour: gives the space free and in all, in bytes
//	ft:id=karl.measure.tick.disk
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=env-gated
//	ft:objective=none
//	anti-test of: TestSizesAreTaken
//	added: 2026-12-23
func TestTheDiskIsMeasuredInBytes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		t.Fatal(err)
	}
	got, err := Disk(dir)(context.Background())
	free := int64(fs.Bavail) * int64(fs.Bsize)
	if err != nil || got["disk.total"] != int64(fs.Blocks)*int64(fs.Bsize) ||
		got["disk.free"] < free/2 || got["disk.free"] > 2*free {
		t.Error(got, err)
	}
}
