// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package meter

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/measure"
	"github.com/uber-go/tally/v4"
)

// TestMain runs the tests beside a throwaway Postgres.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.internal.meter.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestMain(m *testing.M) {
	stop := pgtest.Start()
	code := m.Run()
	stop()
	os.Exit(code)
}

// base is a made up time, well into an hour.
var base = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// everything asks for all the stats there could be.
func everything(t *testing.T, m *Meter) map[string]int64 {
	t.Helper()
	stats, err := m.Stats(context.Background(),
		base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]int64{}
	for _, s := range stats {
		calls[s.Name] = s.Calls
	}
	return calls
}

// gathered starts a meter whose clock stands still, and times one
// operation a second long.
func gathered(t *testing.T) (*Meter, chan time.Time) {
	t.Helper()
	now := base
	m := New(pgtest.Database(t), func() time.Time { return now })
	scope, closer := tally.NewRootScope(tally.ScopeOptions{Reporter: m}, 0)
	ticks := make(chan time.Time)
	sizer := func(context.Context) (map[string]int64, error) {
		return map[string]int64{"events": 7}, nil
	}
	g, err := m.Start(scope, ticks, sizer)
	if err != nil {
		t.Fatal(err)
	}
	for name, took := range map[string]time.Duration{
		"made.up": time.Second, "made.quick": time.Millisecond,
	} {
		_, op := measure.Begin(measure.With(t.Context(), g), name)
		now = now.Add(took)
		op.End(nil)
		now = base
	}
	scope.Timer("made.up/timer").Record(time.Millisecond)
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	return m, ticks
}

// TestTheHourSoFarIsRead asks before the hour has ended.
//
//	tests: Meter.Slow
//	behaviour: gives the slowest of this hour with those already kept
//	ft:id=karl.internal.meter.hour_so_far
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestTheHourSoFarIsRead(t *testing.T) {
	t.Parallel()
	m, _ := gathered(t)
	ctx := context.Background()
	slow, err := m.Slow(ctx, base, 9)
	if err != nil || len(slow) != 2 || slow[0].Name != "made.up" ||
		slow[1].Name != "made.quick" {
		t.Fatalf("slow %+v, %v", slow, err)
	}
	one, err := m.Slow(ctx, base, 1)
	late, other := m.Slow(ctx, base.Add(time.Second), 9)
	if err != nil || other != nil || len(one) != 1 || len(late) != 0 {
		t.Errorf("one %+v, later %+v", one, late)
	}
	if err := m.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestWhatIsMeasuredIsKept times something, ticks, reads it back and
// closes.
//
//	tests: Meter.Start, Meter.Stop, Meter.Close, Meter.Stats
//	behaviour: keeps times, sizes and slow ones, and writes before a read
//	ft:id=karl.internal.meter.kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestWhatIsMeasuredIsKept(t *testing.T) {
	t.Parallel()
	m, ticks := gathered(t)
	if got := everything(t, m); got["made.up"] != 1 ||
		got["made.up/timer"] != 1 {
		t.Fatalf("before any tick: %v", got)
	}
	// A tick is taken only once the one before the last is written.
	for range 3 {
		ticks <- base.Add(time.Minute)
	}
	m.Stop()
	ctx := context.Background()
	slow, err := m.Slow(ctx, base, 9)
	if err != nil || len(slow) != 2 || slow[0].Took != time.Second {
		t.Fatalf("slow %+v, %v", slow, err)
	}
	sizes, err := m.SizesAt(ctx, base.Add(time.Hour))
	if err != nil || sizes["events"] != 7 {
		t.Errorf("sizes %v, %v", sizes, err)
	}
	if err := m.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestAStoppedMeterKeepsNothing uses one before Start and after Close.
//
//	tests: Meter
//	behaviour: takes reports and gives no reads when not measuring
//	anti-test of: TestWhatIsMeasuredIsKept
//	ft:id=karl.internal.meter.stopped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAStoppedMeterKeepsNothing(t *testing.T) {
	t.Parallel()
	m := New("postgres://[", time.Now)
	m.ReportCounter("a", nil, 1)
	m.ReportTimer("a", nil, 1)
	m.ReportHistogramDurationSamples("a", nil, nil, 0, 1, 1)
	m.ReportGauge("a", nil, 1)
	m.ReportHistogramValueSamples("a", nil, nil, 0, 1, 1)
	m.Flush()
	c := m.Capabilities()
	m.Stop()
	ctx := context.Background()
	_, one := m.Slow(ctx, base, 1)
	_, two := m.Stats(ctx, base, base)
	_, three := m.SizesAt(ctx, base)
	if one == nil || two == nil || three == nil || m.Close(ctx) != nil ||
		!c.Reporting() || !c.Tagging() {
		t.Error("a meter that is not measuring had something to say")
	}
	if _, err := m.Start(tally.NoopScope, nil); err == nil {
		t.Error("started on a url that is none")
	}
}

// TestAReadOfNothingWritable has no way to write what is held.
//
//	tests: Meter.Stats, Meter.Slow, Meter.SizesAt, Meter.Close
//	behaviour: says so when the database cannot take what is held
//	ft:id=karl.internal.meter.unwritable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAReadOfNothingWritable(t *testing.T) {
	t.Parallel()
	url := pgtest.Database(t) + "&default_transaction_read_only=on"
	m := New(url, time.Now)
	if _, err := m.Start(tally.NoopScope, nil); err != nil {
		t.Fatal(err)
	}
	m.ReportCounter("made.up:rows", nil, 1)
	ctx := context.Background()
	_, one := m.Slow(ctx, base, 1)
	_, two := m.Stats(ctx, base, base)
	_, three := m.SizesAt(ctx, base)
	if one == nil || two == nil || three == nil || m.Close(ctx) == nil {
		t.Error("a database that takes no writes was believed")
	}
}

// TestAReadThatCannotBeWholeIsRefused spoils the database once its schema
// is made: first it takes no new numbers, then its slow stories are gone.
//
//	tests: Meter.read, Meter.Slow
//	behaviour: refuses a read that would leave out what is held or kept
//	anti-test of: TestTheHourSoFarIsRead
//	ft:id=karl.internal.meter.partial
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestAReadThatCannotBeWholeIsRefused(t *testing.T) {
	t.Parallel()
	url := pgtest.Database(t)
	m := New(url, time.Now)
	g, err := m.Start(tally.NoopScope, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// One operation, which is the slowest of its hour and not yet kept.
	_, op := measure.Begin(measure.With(ctx, g), "made.up")
	op.End(nil)
	m.ReportCounter("made.up:rows", nil, 1)
	none, err := m.Slow(ctx, base, 0)
	if err != nil || len(none) != 0 {
		t.Error("asked for none", none, err)
	}
	pgtest.Execute(t, url,
		"ALTER TABLE measure.points ADD CHECK (n < 0) NOT VALID")
	m.ReportCounter("made.up:rows", nil, 1)
	if _, err := m.Slow(ctx, base, 1); err == nil {
		t.Error("read with what is held left out")
	}
	pgtest.Execute(t, url,
		"ALTER TABLE measure.points DROP CONSTRAINT points_n_check")
	// Nothing is left to write when the stories are taken away.
	if _, err := m.Slow(ctx, base, 1); err != nil {
		t.Fatal(err)
	}
	pgtest.Execute(t, url, "DROP TABLE measure.slow")
	if _, err := m.Slow(ctx, base, 1); err == nil {
		t.Error("gave stories with the kept ones missing")
	}
	if err := m.Close(ctx); err != nil {
		t.Log(err)
	}
}
