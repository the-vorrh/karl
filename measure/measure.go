// Package measure times what karl does, with how much it had to go through,
// so that what is slow can be seen as karl grows.
//
// An operation is begun with a context, and what happens under that context
// is part of it:
//
//	ctx, m := measure.Begin(ctx, "recall.find")
//	defer m.End(&err)
//	done := measure.Stage(ctx, "among")
//	done()
//	measure.Add(ctx, "blocks", n)
//
// What gathers measurements travels in the context, put there by With. With
// none, each call does nothing and allocates nothing.
//
// Times and counts go to a tally scope: an operation under its name, a
// stage under name/stage, and a count under name:count. Slow ones, with the
// whole of their story, go to a keeper.
package measure

import (
	"context"
	"sync"
	"time"

	"github.com/uber-go/tally/v4"
)

// Buckets are the upper edges that times are counted under.
var Buckets = tally.DurationBuckets{
	50 * time.Microsecond, 100 * time.Microsecond,
	250 * time.Microsecond, 500 * time.Microsecond, time.Millisecond,
	2500 * time.Microsecond, 5 * time.Millisecond, 10 * time.Millisecond,
	25 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond,
	250 * time.Millisecond, 500 * time.Millisecond, time.Second,
	2500 * time.Millisecond, 5 * time.Second, 10 * time.Second,
	30 * time.Second, time.Minute, 5 * time.Minute, 10 * time.Minute,
	20 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour,
	// A pass or a follow of an hour has an edge to be told under.
	4 * time.Hour,
}

// usual is how long an operation may take before its story is kept, unless
// it has a limit of its own.
const usual = 250 * time.Millisecond

// limits are the operations that are slow at some other time.
var limits = map[string]time.Duration{
	"recall.find":    200 * time.Millisecond,
	"recall.follow":  5 * time.Second,
	"store.put":      time.Second,
	"store.replace":  2 * time.Second,
	"collect.source": 5 * time.Second,
	"collect.run":    time.Minute,
	"serve.pass":     time.Minute,
}

// key finds the operation a context is under.
type key struct{}

// Config is what a Gatherer is made from. Any of it may be left out.
type Config struct {
	// Scope is where times and counts go.
	Scope tally.Scope
	// Keep is handed the slow ones. It must not block.
	Keep func(Story)
	// Now is the clock.
	Now func() time.Time
	// Limits replace the usual ones for the operations named.
	Limits map[string]time.Duration
}

// Gatherer takes what operations report.
type Gatherer struct {
	// set is what it was made from, with what was left out filled in.
	set Config
	// mu guards the rest.
	mu sync.Mutex
	// hour is the one whose slowest are being watched for.
	hour time.Time
	// worst is the slowest of each operation so far in that hour.
	worst map[string]Story
}

// New makes a Gatherer.
func New(set Config) *Gatherer {
	if set.Scope == nil {
		set.Scope = tally.NoopScope
	}
	if set.Keep == nil {
		set.Keep = func(Story) {}
	}
	if set.Now == nil {
		set.Now = time.Now
	}
	return &Gatherer{set: set, worst: map[string]Story{}}
}

// With returns a context under which operations are measured by g.
func With(ctx context.Context, g *Gatherer) context.Context {
	return context.WithValue(ctx, key{}, &op{g: g})
}

// op is one operation under way. The one With makes has no name, and only
// carries the gatherer.
type op struct {
	// g takes what it reports.
	g *Gatherer
	// parent is the operation it is part of, or nil.
	parent *op
	// name is fixed, and one of a few.
	name string
	// start is when it began.
	start time.Time
	// mu guards what follows, which goroutines may add to.
	mu sync.Mutex
	// story is what is known of it so far.
	story Story
	// inner are the stages of the operations within it, for the story only.
	inner []Part
	// alone names the tags that are its own, not passed within.
	alone map[string]string
}

// Op is a handle on an operation, and does nothing when there is none.
type Op struct {
	// o is the operation, or nil.
	o *op
}

// Begin starts an operation under ctx, and returns the context that what is
// part of it runs under. End it once, with what became of it.
//
// It is a value and not a function so that taking the address of a result
// costs nothing when nothing is measured.
func Begin(ctx context.Context, name string) (context.Context, Op) {
	at, _ := ctx.Value(key{}).(*op)
	if at == nil {
		return ctx, Op{}
	}
	o := &op{g: at.g, name: name, start: at.g.set.Now()}
	if at.name != "" {
		o.parent, o.story.Tags = at, at.tags()
	}
	return context.WithValue(ctx, key{}, o), Op{o}
}

// End finishes the operation. It failed if err points to an error.
func (m Op) End(err *error) {
	if m.o != nil {
		m.o.end(err != nil && *err != nil)
	}
}

// current is the operation ctx is under, or nil.
func current(ctx context.Context) *op {
	o, _ := ctx.Value(key{}).(*op)
	if o == nil || o.name == "" {
		return nil
	}
	return o
}

// nothing ends a stage that is not measured.
var nothing = func() {}

// Stage starts a part of the operation, and returns what ends it. A stage
// that runs several times is counted once, with the times added up.
func Stage(ctx context.Context, name string) (done func()) {
	o := current(ctx)
	if o == nil {
		return nothing
	}
	start := o.g.set.Now()
	return func() {
		took := o.g.set.Now().Sub(start)
		o.mu.Lock()
		defer o.mu.Unlock()
		o.story.Stages = addPart(o.story.Stages, Part{name, took, 1})
	}
}

// Add counts something the operation went through or gave back.
func Add(ctx context.Context, name string, n int64) {
	if o := current(ctx); o != nil {
		o.count(name, n)
	}
}

// Note attaches to the story something that only a slow one will tell, such
// as the words asked for. Notes are never part of a name.
func Note(ctx context.Context, name, value string) {
	if o := current(ctx); o != nil {
		o.set(&o.story.Notes, name, value)
	}
}

// Tag divides an operation's times and counts, as by platform. Use few
// values: each makes its own rows.
func Tag(ctx context.Context, name, value string) {
	if o := current(ctx); o != nil {
		o.set(&o.story.Tags, name, value)
	}
}

// TagAlone is Tag, for a tag that what is within the operation does not
// take, since it would only split their times many ways.
func TagAlone(ctx context.Context, name, value string) {
	if o := current(ctx); o != nil {
		o.set(&o.story.Tags, name, value)
		o.set(&o.alone, name, "")
	}
}

// On says whether what runs under ctx is measured, for a note that would
// cost something to make.
func On(ctx context.Context) bool {
	return current(ctx) != nil
}

// Apart returns a context with ctx's gatherer and no operation, which is
// not cancelled with ctx. It is for work done after an operation has ended,
// which is timed as its own and not as part of that one.
func Apart(ctx context.Context) context.Context {
	o, _ := ctx.Value(key{}).(*op)
	ctx = context.WithoutCancel(ctx)
	if o == nil {
		return ctx
	}
	return With(ctx, o.g)
}
