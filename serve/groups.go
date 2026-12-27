package serve

import (
	"cmp"
	"context"
	"slices"

	"github.com/the-vorrh/karl/collect"
)

// identity is one copy of one session.
type identity struct{ origin, key string }

// job is a source waiting to be collected.
type job struct {
	id     identity
	listed Listed
	group  *group
}

// group is what is known of one lister's sources.
type group struct {
	lister Lister
	// pending is what waits to be collected.
	pending map[identity]job
	// done has the stamp of what was last tried, whether or not it worked,
	// so that nothing is asked of the store for what has not changed.
	done map[identity]string
	// failed has what did not work.
	failed map[identity]Failure
	// read says when each source was last read, as a count of readings.
	read map[identity]int64
	// again says to list and try everything afresh.
	again bool
}

// newGroup is a group with nothing known yet.
func newGroup(l Lister) *group {
	return &group{
		lister:  l,
		pending: map[identity]job{},
		done:    map[identity]string{},
		failed:  map[identity]Failure{},
		read:    map[identity]int64{},
		again:   true,
	}
}

// doubt forgets what was tried, so that each source is checked against its
// mark again. The store may not be the one it was.
func (k *keeper) doubt() {
	for _, g := range k.groups {
		clear(g.done)
		g.again = true
	}
}

// listed lists one group, giving up on it when ctx ends. Reading a large
// archive cannot be interrupted, and a stop must not wait for it.
func (k *keeper) listed(ctx context.Context, g *group) (Listing, bool) {
	found := make(chan Listing, 1)
	again := g.again
	go func() { found <- g.lister.List(ctx, again) }()
	select {
	case listing := <-found:
		return listing, ctx.Err() == nil
	case <-ctx.Done():
		return Listing{}, false
	}
}

// look lists everything and works out what waits.
func (k *keeper) look(ctx context.Context) {
	for i, g := range k.groups {
		listing, ok := k.listed(ctx, g)
		if !ok {
			return
		}
		g.take(listing)
		if !listing.Same {
			k.list(i, listing.Failures)
		}
		k.count(k.groups)
	}
}

// take replaces what waits with what a listing shows to have changed, and
// forgets the sources that are no longer there.
func (g *group) take(listing Listing) {
	if listing.Same {
		return
	}
	g.again = false
	clear(g.pending)
	present := map[identity]bool{}
	for _, l := range listing.Sources {
		id := identity{l.Source.Origin, l.Source.Session.Key}
		present[id] = true
		stamp, tried := g.done[id]
		if !tried || stamp != l.Source.Stamp || stamp == "" {
			g.pending[id] = job{id, l, g}
		}
	}
	for id := range g.done {
		if !present[id] {
			delete(g.done, id)
		}
	}
	for id := range g.failed {
		if !present[id] {
			delete(g.failed, id)
		}
	}
	for id := range g.read {
		if !present[id] {
			delete(g.read, id)
		}
	}
}

// queue is what waits: what has not been read yet, newest first, and then
// what was read longest ago. A source that changes as it is read, and is
// long to read, waits its turn behind the rest, or it would be read for
// ever and they never.
func (k *keeper) queue() []job {
	var jobs []job
	for _, g := range k.groups {
		for _, j := range g.pending {
			jobs = append(jobs, j)
		}
	}
	slices.SortFunc(jobs, func(a, b job) int {
		turn := cmp.Compare(a.group.read[a.id], b.group.read[b.id])
		return cmp.Or(turn,
			b.listed.Modified.Compare(a.listed.Modified),
			cmp.Compare(a.id.key, b.id.key),
			cmp.Compare(a.id.origin, b.id.origin))
	})
	return jobs
}

// settle takes a job off what waits. A source that failed is not tried
// again until it changes or everything is checked afresh.
func (k *keeper) settle(j job, failures []collect.Failure) {
	g := j.group
	delete(g.pending, j.id)
	g.done[j.id] = j.listed.Source.Stamp
	k.turn++
	g.read[j.id] = k.turn
	delete(g.failed, j.id)
	if len(failures) > 0 {
		origin := cmp.Or(j.id.origin, j.id.key)
		reason := failures[0].Err.Error()
		g.failed[j.id] = Failure{Origin: origin, Reason: reason}
		k.log.Warn("a source failed", "origin", origin, "error", reason)
	} else {
		k.took()
		k.loaded = true
	}
	k.count(k.groups)
}
