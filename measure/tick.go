package measure

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"
)

const (
	// keepMinutes is how long rows stay by the minute, before they become
	// rows by the hour.
	keepMinutes = 30 * 24 * time.Hour
	// large is how many events stored make a collection large enough to
	// measure sizes again at once.
	large = 10_000
)

// Sizer measures how much there is of some things, by name.
type Sizer func(context.Context) (map[string]int64, error)

// sizing is what measures sizes, and when it last did.
type sizing struct {
	// sizers each give some of the sizes.
	sizers []Sizer
	// hour is the one they were last taken in.
	hour time.Time
	// day is the one minutes were last rolled into hours.
	day time.Time
}

// Size adds something to measure each hour.
func (r *Reporter) Size(of Sizer) {
	r.sizing.sizers = append(r.sizing.sizers, of)
}

// Run ticks each time one is sent, until the channel closes or ctx ends.
// Send it a time.Ticker's, a few times a minute.
func (r *Reporter) Run(ctx context.Context, ticks <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case now, ok := <-ticks:
			if !ok {
				return
			}
			if err := r.Tick(ctx, now); err != nil {
				r.add("measure:failed", nil, 0, 1)
			}
		}
	}
}

// Tick writes the minutes that are done. Each hour, and after much has been
// stored, it measures sizes, and each day it turns old minutes into hours.
func (r *Reporter) Tick(ctx context.Context, now time.Time) error {
	err := r.write(ctx, now.Truncate(time.Minute))
	r.mu.Lock()
	much := r.added >= large
	r.mu.Unlock()
	if hour := now.Truncate(time.Hour); much || hour.After(r.sizing.hour) {
		if failed := r.sample(ctx, now); failed != nil {
			err = errors.Join(err, failed)
		} else {
			r.sizing.hour = hour
		}
	}
	if day := now.Truncate(24 * time.Hour); day.After(r.sizing.day) {
		failed := r.db.roll(ctx, now.Add(-keepMinutes))
		if failed != nil {
			return errors.Join(err, failed)
		}
		r.sizing.day = day
	}
	return err
}

// sample asks each sizer and writes what they say.
func (r *Reporter) sample(ctx context.Context, now time.Time) error {
	r.mu.Lock()
	r.added = 0
	r.mu.Unlock()
	all := map[string]int64{}
	var failed error
	for _, size := range r.sizing.sizers {
		got, err := size(ctx)
		failed = errors.Join(failed, err)
		for what, n := range got {
			all[what] = n
		}
	}
	return errors.Join(failed, r.db.sizes(ctx, now, all))
}

// Write writes all that is held, the minute under way too, so that a read
// sees it.
func (r *Reporter) Write(ctx context.Context) error {
	return r.write(ctx, r.now().Add(time.Hour))
}

// Close writes the last of it. Close the scope and flush the gatherer
// first: puzzlemouth closes its scope only as Serve returns, so close the
// reporter after that.
func (r *Reporter) Close(ctx context.Context) error {
	return r.Write(ctx)
}

// Disk measures the space of the file system a path is on.
func Disk(path string) Sizer {
	return func(context.Context) (map[string]int64, error) {
		var fs syscall.Statfs_t
		if err := syscall.Statfs(path, &fs); err != nil {
			return nil, fmt.Errorf("measure: disk: %w", err)
		}
		block := int64(fs.Bsize)
		// #nosec G115 -- a real volume has far fewer than 2^63 blocks
		return map[string]int64{
			"disk.free":  int64(fs.Bavail) * block,
			"disk.total": int64(fs.Blocks) * block,
		}, nil
	}
}
