package collect

import (
	"context"
	"fmt"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// copyIndex is the line index the store holds for one copy.
type copyIndex struct {
	store Store
	copy  string
}

// Find is the store's FindLines, for this copy.
func (i copyIndex) Find(ctx context.Context,
	refs []int64) ([]stream.Line, error) {
	return i.store.FindLines(ctx, i.copy, refs)
}

// Add is the store's AddLines, for this copy.
func (i copyIndex) Add(ctx context.Context, lines []stream.Line) error {
	return i.store.AddLines(ctx, i.copy, lines)
}

// readOn puts what is new in a source that is only added to, and saves
// where the read got to with the last of it.
//
// A read that fails keeps what it gave, and saves nothing, so the next one
// goes over the same ground and adds only what is missing.
func (c *collector) readOn(ctx context.Context,
	source stream.Source) error {
	name := markName(source)
	reading, err := c.begin(ctx, source, name)
	if err != nil {
		return err
	}
	source.Account = reading.Account
	b, err := c.take(ctx, source, reading.Items)
	if err != nil {
		return err
	}
	b.read()
	return c.reach(ctx, b, source, reading)
}

// begin starts a read from what the store holds. One that starts again
// has the copy forgotten first, so that nothing old is taken for new.
func (c *collector) begin(ctx context.Context, source stream.Source,
	name string) (stream.Reading, error) {
	defer measure.Stage(ctx, "resume")()
	state, err := c.store.Reached(ctx, name)
	if err != nil {
		return stream.Reading{}, err
	}
	reading, err := source.ReadOn(ctx, state,
		copyIndex{store: c.store, copy: name})
	if err != nil {
		return stream.Reading{}, fmt.Errorf("read: %w", err)
	}
	if !reading.Again {
		measure.Add(ctx, "resumed", 1)
		return reading, nil
	}
	return reading, c.store.Forget(ctx, name)
}

// reach puts the last of a read's items, where it got to and the copy's
// account, together.
func (c *collector) reach(ctx context.Context, b *batch,
	source stream.Source, reading stream.Reading) error {
	defer measure.Stage(ctx, "put")()
	measure.Add(ctx, "items", int64(len(b.items)))
	state, lines := reading.Reached()
	reach := stream.Reach{Copy: markName(source), State: state,
		Lines: lines, Modified: reading.Modified}
	if b.accounted {
		closing, err := c.closing(ctx, b, accountName(source),
			reading.Account, reading.Again)
		if err != nil {
			return err
		}
		reach.Close = closing
	}
	added, err := c.store.PutReached(ctx, b.session, b.items, reach)
	if err != nil {
		return err
	}
	c.report.Added += added
	return nil
}
