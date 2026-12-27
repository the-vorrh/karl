// Package meter is karl's measuring while it serves: it takes what tally
// reports and what is slow, writes them to karl's database, and reads them
// back.
//
// A Meter is made before the service starts, since puzzlemouth wants its
// reporter then, and does nothing until Start. Puzzlemouth closes its scope
// only as Serve returns, so Close comes after that.
package meter

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/serve"
	"github.com/uber-go/tally/v4"
)

// errStopped says there is no measuring to read.
var errStopped = errors.New("meter: not measuring")

// Meter is one service's measuring.
type Meter struct {
	// url is the database's.
	url string
	// now is the clock.
	now func() time.Time
	// on is nil until Start.
	on atomic.Pointer[running]
}

// running is what a started Meter has.
type running struct {
	db       *measure.DB
	reporter *measure.Reporter
	gatherer *measure.Gatherer
	// cancel ends the ticking, and done closes once it has.
	cancel context.CancelFunc
	done   chan struct{}
}

// New is a meter of the database at url, by the clock given.
func New(url string, now func() time.Time) *Meter {
	return &Meter{url: url, now: now}
}

// Start begins gathering: times and counts go to scope, and each tick
// writes what is done and, hourly, what each sizer says. The database need
// not be up.
func (m *Meter) Start(
	scope tally.Scope, ticks <-chan time.Time, sizers ...measure.Sizer,
) (*measure.Gatherer, error) {
	db, err := measure.Later(m.url)
	if err != nil {
		return nil, err
	}
	r := measure.NewReporter(db, m.now)
	for _, size := range sizers {
		r.Size(size)
	}
	ctx, cancel := context.WithCancel(context.Background())
	on := &running{db: db, reporter: r, cancel: cancel,
		done: make(chan struct{})}
	on.gatherer = measure.New(measure.Config{
		Scope: scope, Keep: r.Keep, Now: m.now})
	m.on.Store(on)
	go on.tick(ctx, ticks)
	return on.gatherer, nil
}

// tick hands each tick to the gatherer, for the slowest of an hour that has
// ended, and then to the reporter.
func (on *running) tick(ctx context.Context, ticks <-chan time.Time) {
	defer close(on.done)
	written := make(chan time.Time)
	reported := make(chan struct{})
	go func() {
		defer close(reported)
		on.reporter.Run(ctx, written)
	}()
	defer func() { <-reported }()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticks:
			on.gatherer.Flush(now)
			select {
			case written <- now:
			case <-ctx.Done():
			}
		}
	}
}

// Stop ends the ticking and gives up the slowest of the hour so far. What
// is held is still to be written, by Close.
func (m *Meter) Stop() {
	on := m.on.Load()
	if on == nil {
		return
	}
	on.cancel()
	<-on.done
	on.gatherer.Flush(m.now().Add(time.Hour))
}

// Close writes all that is held and lets the database go. It is for after
// the scope has closed.
func (m *Meter) Close(ctx context.Context) error {
	on := m.on.Swap(nil)
	if on == nil {
		return nil
	}
	defer on.db.Close()
	on.cancel()
	<-on.done
	return on.reporter.Close(ctx)
}

// read writes what is held, so that a read sees it, and gives what is
// running.
func (m *Meter) read(ctx context.Context) (*running, error) {
	on := m.on.Load()
	if on == nil {
		return nil, errStopped
	}
	if err := on.reporter.Write(ctx); err != nil {
		return nil, err
	}
	return on, nil
}

// Slow is measure.DB's, with what is held written first, and with the
// slowest of the hour so far, which are not yet written.
func (m *Meter) Slow(
	ctx context.Context, since time.Time, limit int,
) ([]measure.Story, error) {
	on, err := m.read(ctx)
	if err != nil {
		return nil, err
	}
	all, err := on.db.Slow(ctx, since, limit)
	if err != nil {
		return nil, err
	}
	for _, s := range on.gatherer.Worst() {
		if !s.At.Before(since) {
			all = append(all, s)
		}
	}
	slices.SortStableFunc(all, func(a, b measure.Story) int {
		return cmp.Compare(b.Took, a.Took)
	})
	return all[:min(len(all), max(limit, 0))], nil
}

// Stats is measure.DB's, with what is held written first.
func (m *Meter) Stats(
	ctx context.Context, from, to time.Time,
) ([]measure.Stat, error) {
	on, err := m.read(ctx)
	if err != nil {
		return nil, err
	}
	return on.db.Stats(ctx, from, to)
}

// SizesAt is measure.DB's.
func (m *Meter) SizesAt(
	ctx context.Context, at time.Time,
) (map[string]int64, error) {
	on, err := m.read(ctx)
	if err != nil {
		return nil, err
	}
	return on.db.SizesAt(ctx, at)
}

// ReportCounter passes a count to the reporter, once there is one.
func (m *Meter) ReportCounter(
	name string, tags map[string]string, value int64,
) {
	if on := m.on.Load(); on != nil {
		on.reporter.ReportCounter(name, tags, value)
	}
}

// ReportHistogramDurationSamples passes times on.
func (m *Meter) ReportHistogramDurationSamples(
	name string, tags map[string]string, buckets tally.Buckets,
	lower, upper time.Duration, samples int64,
) {
	if on := m.on.Load(); on != nil {
		on.reporter.ReportHistogramDurationSamples(
			name, tags, buckets, lower, upper, samples)
	}
}

// ReportTimer passes a time on.
func (m *Meter) ReportTimer(
	name string, tags map[string]string, took time.Duration,
) {
	if on := m.on.Load(); on != nil {
		on.reporter.ReportTimer(name, tags, took)
	}
}

// ReportGauge passes over a gauge, which karl has none of.
func (m *Meter) ReportGauge(string, map[string]string, float64) {}

// ReportHistogramValueSamples passes over those too.
func (m *Meter) ReportHistogramValueSamples(
	string, map[string]string, tally.Buckets, float64, float64, int64,
) {
}

// Capabilities says what the meter takes.
func (m *Meter) Capabilities() tally.Capabilities { return m }

// Reporting says that it reports.
func (m *Meter) Reporting() bool { return true }

// Tagging says that it keeps tags.
func (m *Meter) Tagging() bool { return true }

// Flush does nothing: writing is on the reporter's own time.
func (m *Meter) Flush() {}

// A Meter is what puzzlemouth reports to and what serve reads.
var (
	_ tally.StatsReporter = (*Meter)(nil)
	_ serve.Book          = (*Meter)(nil)
)
