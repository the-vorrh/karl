package tool

import (
	"context"
	"sync"
	"time"
)

// holdFor is how long mail is kept for whoever was first given it to say
// that it came. That takes a moment, so past this it is taken to be lost,
// and given to the next who asks.
const holdFor = 2 * time.Second

// Desk hands out each reader's mail to one asker at a time. An asker has the
// mail until it gives the receipt back, or until it has had long enough, and
// another for the same reader waits. All who share one must use the same
// Desk; a nil one makes nobody wait.
type Desk struct {
	mu   sync.Mutex
	held map[string]*hold
	// keep is how long mail is kept, or zero for holdFor.
	keep time.Duration
}

// hold is one reader's mail being had by one asker.
type hold struct {
	desk    *Desk
	place   string
	receipt string
	until   time.Time
	// freed is closed when it is over.
	freed chan struct{}
}

// take waits for a reader's mail to be free, and holds it.
func (d *Desk) take(ctx context.Context, place string) (*hold, error) {
	if d == nil {
		return nil, nil
	}
	for {
		mine, theirs := d.try(place)
		if mine != nil {
			return mine, nil
		}
		late := time.NewTimer(time.Until(theirs.until))
		select {
		case <-theirs.freed:
		case <-late.C:
		case <-ctx.Done():
			late.Stop()
			return nil, ctx.Err()
		}
		late.Stop()
	}
}

// try holds a reader's mail, or gives the hold that is in the way.
func (d *Desk) try(place string) (mine, theirs *hold) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	if h := d.held[place]; h != nil && now.Before(h.until) {
		return nil, h
	}
	if d.held == nil {
		d.held = map[string]*hold{}
	}
	keep := d.keep
	if keep == 0 {
		keep = holdFor
	}
	mine = &hold{desk: d, place: place, until: now.Add(keep),
		freed: make(chan struct{})}
	d.held[place] = mine
	return mine, nil
}

// await keeps the hold until its receipt comes back.
func (h *hold) await(receipt string) {
	if h == nil {
		return
	}
	h.desk.mu.Lock()
	defer h.desk.mu.Unlock()
	h.receipt = receipt
}

// free ends the hold.
func (h *hold) free() {
	if h != nil {
		h.desk.end(h.place, func(now *hold) bool { return now == h })
	}
}

// returned ends the hold that a receipt is of, if there is still one.
func (d *Desk) returned(place, receipt string) {
	if d != nil {
		d.end(place, func(now *hold) bool {
			return now.receipt == receipt
		})
	}
}

// end ends the hold on a reader's mail, if it is the one meant.
func (d *Desk) end(place string, meant func(*hold) bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if h := d.held[place]; h != nil && meant(h) {
		close(h.freed)
		delete(d.held, place)
	}
}
