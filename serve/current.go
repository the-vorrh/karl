package serve

import (
	"context"
	"errors"
	"iter"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/sentinel"
	"github.com/the-vorrh/karl/sessions"
	"github.com/the-vorrh/karl/stream"
)

const (
	// slice is how long work goes on before a rest is owed.
	slice = 100 * time.Millisecond
	// longestRest bounds one rest. A rest can fall inside a replace, whose
	// transaction the database ends if left idle for a minute.
	longestRest = 10 * time.Second
)

// run makes the parts and then keeps karl current until ctx ends.
func (s *Server) run(ctx context.Context) {
	defer close(s.done)
	parts, ok := s.made(ctx)
	if !ok {
		return
	}
	if parts.Close != nil {
		defer parts.Close()
	}
	s.keep(ctx, parts)
}

// made builds the parts, trying again after a pause when that fails.
func (s *Server) made(ctx context.Context) (Parts, bool) {
	pause := s.timing.Retry
	for ctx.Err() == nil {
		// Making them reads the index through and checks it.
		s.doing("checking its index")
		parts, err := s.build(ctx)
		s.note("index", err)
		if err == nil {
			s.publish(parts)
			return parts, true
		}
		s.sleep(ctx, pause)
		pause = min(2*pause, s.timing.MaxPause)
	}
	return Parts{}, false
}

// keeper is one server's keeping of its parts current.
type keeper struct {
	*Server
	parts  Parts
	groups []*group
	// woke is when work last started after a rest.
	woke time.Time
	// loaded says something was stored since memory was last let go.
	loaded bool
	// watched says the sentinels have looked at least once.
	watched bool
	// turn counts the sources read.
	turn int64
}

// keep passes over everything, waits, and does it again.
func (s *Server) keep(ctx context.Context, parts Parts) {
	k := &keeper{Server: s, parts: parts}
	for _, l := range parts.Listers {
		k.groups = append(k.groups, newGroup(l))
	}
	pause, checked := s.timing.Retry, s.now()
	for ctx.Err() == nil {
		if s.now().Sub(checked) >= s.timing.Recheck {
			k.doubt()
			checked = s.now()
		}
		more, err := k.pass(ctx)
		switch {
		case err != nil:
			s.idle(ctx, pause)
			pause = min(2*pause, s.timing.MaxPause)
		case !more:
			pause = s.timing.Retry
			s.idle(ctx, s.timing.Every)
		}
	}
}

// pass lists, collects and follows once, timed as serve.pass. more says it
// stopped to list again with work still waiting.
func (k *keeper) pass(ctx context.Context) (more bool, err error) {
	ctx, m := measure.Begin(ctx, "serve.pass")
	defer m.End(&err)
	defer k.counted(k.beginPass(), &more)
	if err := k.ping(ctx); err != nil {
		return false, err
	}
	if !k.room() {
		err := k.follow(ctx)
		k.doing("paused for disk space")
		return false, err
	}
	more, err = k.gather(ctx)
	if err != nil || ctx.Err() != nil {
		return more, err
	}
	if err := k.follow(ctx); err != nil {
		return false, err
	}
	if more {
		return true, nil
	}
	k.finish()
	err = errors.Join(k.lapse(ctx), k.watch(ctx))
	k.letGo()
	return false, err
}

// watch looks over what karl has taken in, after a whole pass that stored
// something or the first of all.
func (k *keeper) watch(ctx context.Context) error {
	if k.parts.Sentinel == nil || k.watched && !k.loaded {
		return nil
	}
	report, first, err := sentinel.Look(ctx, k.parts.Sentinel,
		k.config.Known, true)
	if err != nil {
		return err
	}
	for _, each := range first {
		k.log.Warn("a new type", "type", each)
	}
	k.watched = true
	k.sentinels(report)
	return nil
}

// lapse drops what is kept to read on in files that have not been written
// to lately. Everything waiting has been read by now, so a file written to
// again has said so.
func (k *keeper) lapse(ctx context.Context) error {
	if k.parts.Lapse == nil {
		return nil
	}
	return k.parts.Lapse(ctx, k.now().Add(-sessions.ReadOnWithin))
}

// gather lists everything and collects what has changed.
func (k *keeper) gather(ctx context.Context) (more bool, err error) {
	k.doing("listing")
	done := measure.Stage(ctx, "list")
	k.look(ctx)
	done()
	defer measure.Stage(ctx, "collect")()
	return k.work(ctx, k.queue())
}

// letGo gives back what storing left held, once nothing waits. The
// database's server processes keep what they have used for as long as their
// connections last, and the runtime keeps freed memory for a while.
func (k *keeper) letGo() {
	if !k.loaded {
		return
	}
	k.loaded = false
	if k.parts.Release != nil {
		k.parts.Release()
	}
	// Pools give up what they hold over two collections, the second of
	// which FreeOSMemory makes before it gives the memory back.
	runtime.GC()
	debug.FreeOSMemory()
}

// ping finds out whether the database answers, and says so.
func (k *keeper) ping(ctx context.Context) error {
	err := k.parts.Ping(ctx)
	if ctx.Err() == nil {
		k.note("database", err)
	}
	return err
}

// follow brings the index up to the store.
func (k *keeper) follow(ctx context.Context) error {
	k.doing("indexing")
	defer measure.Stage(ctx, "follow")()
	err := k.parts.Follower.Follow(ctx)
	if ctx.Err() == nil {
		k.note("index", err)
	}
	return err
}

// work collects the jobs while the index follows. It stops early when it
// is time to list again, when the disk is short and when the store fails.
func (k *keeper) work(
	ctx context.Context, jobs []job,
) (more bool, err error) {
	if len(jobs) == 0 {
		return false, nil
	}
	stop := k.meanwhile(ctx)
	defer stop()
	began := k.now()
	k.woke = began
	for i, j := range jobs {
		later := i > 0 && k.now().Sub(began) >= k.timing.Relist
		if ctx.Err() != nil || later || !k.room() {
			return true, nil
		}
		k.doing("collecting")
		if err := k.one(ctx, j); err != nil {
			return true, err
		}
		measure.Add(ctx, "sources", 1)
		k.breathe(ctx)
	}
	return false, nil
}

// one collects a single source and notes how it went. The error is one that
// stops all the others too.
func (k *keeper) one(ctx context.Context, j job) error {
	source := j.listed.Source
	source.Items = k.paced(ctx, source.Items)
	report, err := k.parts.Collect(ctx, only(source))
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		k.note("database", err)
		k.doubt()
		return err
	}
	k.brought(report)
	k.settle(j, report.Failures)
	return nil
}

// only is a run of one source.
func only(source stream.Source) iter.Seq2[stream.Source, error] {
	return func(yield func(stream.Source, error) bool) {
		yield(source, nil)
	}

}

// paced rests between a source's items when the work has gone on a while,
// so that a very large session does not hog the machine either.
func (k *keeper) paced(
	ctx context.Context, items iter.Seq2[stream.Item, error],
) iter.Seq2[stream.Item, error] {
	return func(yield func(stream.Item, error) bool) {
		for item, err := range items {
			if !yield(item, err) {
				return
			}
			k.breathe(ctx)
		}
	}
}

// breathe rests in proportion to the work done since the last rest.
func (k *keeper) breathe(ctx context.Context) {
	busy := k.now().Sub(k.woke)
	if busy < slice || k.timing.Rest < 0 {
		return
	}
	owed := time.Duration(float64(busy) * k.timing.Rest)
	k.sleep(ctx, min(owed, longestRest))
	k.woke = k.now()
}

// meanwhile has the index follow now and then until stopped, so that a long
// load can be searched. It waits ten times as long as following took, since
// each time the index is written.
func (k *keeper) meanwhile(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		wait := k.timing.FollowEvery
		for {
			select {
			case <-ctx.Done():
				return
			case <-k.after(wait):
			}
			began := k.now()
			// The follow that ends the pass reports any failure.
			_ = k.parts.Follower.Follow(ctx)
			wait = max(k.timing.FollowEvery, 10*k.now().Sub(began))
		}
	}()
	return func() { cancel(); <-ended }
}
