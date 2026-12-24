package measure

// The reporter gathers in memory what the scope reports and what is slow,
// and writes it down on its own time, so that nothing karl answers waits on
// the database. What it cannot hold, it drops and counts.

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/uber-go/tally/v4"
)

// The most the reporter holds unwritten.
const (
	// maxPoints bounds the different rows of times and counts.
	maxPoints = 100_000
	// maxSlow bounds the slow stories.
	maxSlow = 1000
)

// dropped is the count of what was let go for want of room.
const dropped = "measure:dropped"

// point is one row of times or counts yet to be written.
type point struct {
	// at is the minute.
	at time.Time
	// name is what was reported, and tags how it was divided.
	name, tags string
	// le is the upper edge of a time in microseconds, or zero for a count.
	le int64
}

// held is what waits to be written.
type held struct {
	// points are the rows of times and counts, and how many each has.
	points map[point]int64
	// slow are the stories kept.
	slow []Story
}

// Reporter is where a tally scope and a Gatherer send what they measure.
type Reporter struct {
	// db is where it is written.
	db *DB
	// now is the clock.
	now func() time.Time
	// most bounds the points and slow stories held.
	mostPoints, mostSlow int
	// mu guards what follows.
	mu sync.Mutex
	// held waits to be written.
	held held
	// lost counts what there was no room for.
	lost int64
	// added counts the events stored since sizes were last taken.
	added int64
	// sizing is what measures sizes, and when it last did.
	sizing sizing
}

// NewReporter makes a reporter that writes to db, reading the time from now,
// or from the system's clock when that is nil.
func NewReporter(db *DB, now func() time.Time) *Reporter {
	if now == nil {
		now = time.Now
	}
	return &Reporter{db: db, now: now,
		mostPoints: maxPoints, mostSlow: maxSlow,
		held: held{points: map[point]int64{}}}
}

// add counts n at a point of this minute, or drops it for want of room. The
// caller holds no lock.
func (r *Reporter) add(name string, tags map[string]string, le, n int64) {
	p := point{r.now().Truncate(time.Minute), name, flat(tags), le}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.held.points[p]
	if !ok && len(r.held.points) >= r.mostPoints {
		r.lost += n
		return
	}
	r.held.points[p] += n
	// Counted once, where they are stored, not where that is part of more.
	stored := strings.HasPrefix(name, "store.")
	if stored && strings.HasSuffix(name, ":added") {
		r.added += n
	}
}

// flat writes tags as one string, in the order of their names.
func flat(tags map[string]string) string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(tags)) {
		out = append(out, k+"="+tags[k])
	}
	return strings.Join(out, ",")
}

// Keep holds a slow story until it is written. It never blocks.
func (r *Reporter) Keep(s Story) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.held.slow) >= r.mostSlow {
		r.lost++
		return
	}
	r.held.slow = append(r.held.slow, s)
}

// ReportCounter takes a count from the scope.
func (r *Reporter) ReportCounter(
	name string, tags map[string]string, value int64,
) {
	r.add(name, tags, 0, value)
}

// ReportHistogramDurationSamples takes times from the scope, counted under
// the upper edge of their bucket.
func (r *Reporter) ReportHistogramDurationSamples(
	name string, tags map[string]string, _ tally.Buckets,
	_, upper time.Duration, samples int64,
) {
	r.add(name, tags, max(upper.Microseconds(), 1), samples)
}

// ReportTimer takes one time, under itself.
func (r *Reporter) ReportTimer(
	name string, tags map[string]string, took time.Duration,
) {
	r.add(name, tags, max(took.Microseconds(), 1), 1)
}

// ReportGauge is not used by karl, and is passed over.
func (r *Reporter) ReportGauge(string, map[string]string, float64) {}

// ReportHistogramValueSamples is not used either.
func (r *Reporter) ReportHistogramValueSamples(
	string, map[string]string, tally.Buckets, float64, float64, int64,
) {
}

// Capabilities says what the reporter takes.
func (r *Reporter) Capabilities() tally.Capabilities { return r }

// Reporting says that it reports.
func (r *Reporter) Reporting() bool { return true }

// Tagging says that it keeps tags.
func (r *Reporter) Tagging() bool { return true }

// Flush does nothing: writing is on the reporter's own time, by Tick.
func (r *Reporter) Flush() {}

// take removes what is held from before a minute.
func (r *Reporter) take(before time.Time) held {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lost > 0 {
		p := point{at: r.now().Truncate(time.Minute), name: dropped}
		r.held.points[p] += r.lost
		r.lost = 0
	}
	out := held{points: map[point]int64{}, slow: r.held.slow}
	for p, n := range r.held.points {
		if p.at.Before(before) {
			out.points[p] = n
			delete(r.held.points, p)
		}
	}
	r.held.slow = nil
	return out
}

// restore puts back what could not be written, as far as there is room.
func (r *Reporter) restore(h held) {
	for p, n := range h.points {
		r.mu.Lock()
		_, ok := r.held.points[p]
		if ok || len(r.held.points) < r.mostPoints {
			r.held.points[p] += n
		} else {
			r.lost += n
		}
		r.mu.Unlock()
	}
	for _, s := range h.slow {
		r.Keep(s)
	}
}

// write sends what is held from before a minute to the database, and keeps
// it if that fails.
func (r *Reporter) write(ctx context.Context, before time.Time) error {
	h := r.take(before)
	if len(h.points) == 0 && len(h.slow) == 0 {
		return nil
	}
	if err := r.db.write(ctx, h); err != nil {
		r.restore(h)
		return err
	}
	return nil
}
