// Package collect puts what has changed in the sources into the store. A
// source whose stamp equals its mark is left unread. A mark is set only once
// everything is stored, so anything else is read again next time.
// Each copy of a session, told apart by its origin, has a mark of its own.
//
// A Whole source is replaced in one call, or not at all if reading it fails.
// A growing one is put in bounded batches, and keeps what was read before a
// failure. Neither is held whole.
//
// A session kept whole in two places cannot be replaced by either, or each
// would drop what only the other holds. The first copy stored replaces it
// until another turns up, and from then on every copy only adds to it, so
// what one copy removes stays.
//
// The store does not say whether an error is the source's fault. So after a
// failure the store is asked to write a mark of no consequence: if it can,
// the source is reported and the rest go on, and if not, the run stops.
package collect

import (
	"context"
	"errors"
	"fmt"
	"iter"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// Store is what collect needs of a store, which *store.Store has. Put and
// ReplaceFrom say how many events were new. Put must not keep the slice it
// is given, and ReplaceFrom takes a session's items as they are read.
//
// The rest is for a source that is read on: how far each copy got, and
// where its lines are.
type Store interface {
	Put(context.Context, stream.Session, []stream.Item) (int, error)
	ReplaceFrom(context.Context, stream.Session,
		iter.Seq2[stream.Item, error]) (int, error)
	Mark(ctx context.Context, source string) (string, error)
	SetMark(ctx context.Context, source, mark string) error
	PutReached(context.Context, stream.Session, []stream.Item,
		stream.Reach) (int, error)
	Reached(ctx context.Context, copy string) ([]byte, error)
	Forget(ctx context.Context, copy string) error
	FindLines(ctx context.Context, copy string,
		refs []int64) ([]stream.Line, error)
	AddLines(ctx context.Context, copy string, lines []stream.Line) error
	Held(ctx context.Context, session string, keys []string) (int64, error)
}

const (
	// markPrefix keeps collect's marks apart from other uses of marks.
	markPrefix = "collect:"
	// wholePrefix marks which copy, if only one, holds a whole session.
	wholePrefix = "collect.whole:"
	// shared is that mark once there is more than one copy.
	shared = "*"
	// probe is the mark written to see whether the store still works. It
	// lacks the prefix's colon, so no session's mark can be it.
	probe = "collect.probe"
)

// Report says what a run did. Seen is always the sum of Unchanged, Stored
// and Failed, even when the run stopped early.
type Report struct {
	// Seen counts the sources met, and the errors met in place of one.
	Seen int
	// Unchanged counts those left unread.
	Unchanged int
	// Stored counts those stored entirely and marked.
	Stored int
	// Failed counts the rest.
	Failed int
	// Added counts the events found new, names among them.
	Added int
	// Replaced counts the events handed to ReplaceFrom, names left out,
	// new or not.
	Replaced int
	// Failures has one entry for each of the Failed.
	Failures []Failure
}

// Failure is a source that could not be stored.
type Failure struct {
	// Session is zero when the error came in place of a source.
	Session stream.Session
	// Err is why, and wraps what caused it.
	Err error
}

// collector is the state of one run.
type collector struct {
	store  Store
	report Report
}

// Run stores every source that has changed. A source that fails is in the
// Report and the rest go on. The error is for what stops them all: a
// cancelled context, or a store that no longer takes writes.
func Run(
	ctx context.Context, store Store,
	sources iter.Seq2[stream.Source, error],
) (report Report, err error) {
	ctx, m := measure.Begin(ctx, "collect.run")
	defer m.End(&err)
	c := &collector{store: store}
	if stop := c.each(ctx, sources); stop != nil {
		return c.report, stop
	}
	if err := ctx.Err(); err != nil {
		return c.report, fmt.Errorf("collect: %w", err)
	}
	return c.report, nil
}

// each deals with every source in turn, timing how long each takes to be
// listed.
func (c *collector) each(
	ctx context.Context, sources iter.Seq2[stream.Source, error],
) (stop error) {
	listed := measure.Stage(ctx, "list")
	for source, err := range sources {
		listed()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			c.report.Seen++
			c.fail(stream.Session{}, err)
		} else if stop = c.one(ctx, source); stop != nil {
			return stop
		}
		listed = measure.Stage(ctx, "list")
	}
	listed()
	return nil
}

// one deals with a single source. The error it returns stops the run.
func (c *collector) one(ctx context.Context, source stream.Source) error {
	ctx, m := measure.Begin(ctx, "collect.source")
	measure.Tag(ctx, "platform", source.Session.Platform)
	var err error
	defer m.End(&err)
	c.report.Seen++
	if err = c.stored(ctx, source); err == nil {
		return nil
	}
	c.fail(source.Session, err)
	return c.broken(ctx, err)
}

// stored leaves a source whose mark says it has not changed, and otherwise
// writes it and marks it.
func (c *collector) stored(ctx context.Context, source stream.Source) error {
	name := markName(source)
	mark, err := c.mark(ctx, name)
	if err == nil && source.Stamp != "" && mark == source.Stamp {
		c.report.Unchanged++
		measure.Add(ctx, "unchanged", 1)
		return nil
	}
	if err == nil {
		err = c.write(ctx, source)
	}
	if err == nil && source.Stamp != "" {
		err = c.setMark(ctx, name, source.Stamp)
	}
	if err == nil {
		c.report.Stored++
	}
	return err
}

// mark reads a mark, as part of the stamp stage.
func (c *collector) mark(ctx context.Context, name string) (string, error) {
	defer measure.Stage(ctx, "stamp")()
	return c.store.Mark(ctx, name)
}

// setMark writes a mark, as part of the stamp stage.
func (c *collector) setMark(ctx context.Context, name, mark string) error {
	defer measure.Stage(ctx, "stamp")()
	return c.store.SetMark(ctx, name, mark)
}

// markName is the mark of one copy of a session, which is that of the
// session when it has no origin. The key's length is given, so that no key
// and origin can be taken for another pair.
func markName(source stream.Source) string {
	key := source.Session.Key
	return fmt.Sprintf("%s%d:%s%s",
		markPrefix, len(key), key, source.Origin)
}

// fail records a failure.
func (c *collector) fail(session stream.Session, err error) {
	c.report.Failed++
	err = fmt.Errorf("collect: %q: %w", session.Key, err)
	c.report.Failures = append(c.report.Failures, Failure{session, err})
}

// broken tells whether a failure is one that stops the run.
func (c *collector) broken(ctx context.Context, cause error) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("collect: %w", err)
	}
	if err := c.store.SetMark(ctx, probe, ""); err != nil {
		return fmt.Errorf("collect: the store is failing: %w",
			errors.Join(cause, err))
	}
	return nil
}
