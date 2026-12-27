package collect

import (
	"context"
	"errors"
	"fmt"
	"iter"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
	"google.golang.org/protobuf/proto"
)

const (
	// maxItems bounds how many items one Put is given.
	maxItems = 1000
	// maxBytes bounds how much one Put is given, though a single item
	// larger than this still goes, alone.
	maxBytes = 1 << 20
	// overhead stands for what an item costs beside its strings.
	overhead = 256
)

// batch is the part of a growing source that is waiting to be put.
type batch struct {
	session stream.Session
	items   []stream.Item
	bytes   int
	// sent says Put has been called, which records even an empty session.
	sent bool
	// accounted says the source keeps an account, and given, held and
	// added count what the puts so far were given, held and added.
	accounted          bool
	given, held, added int64
	// read ends the reading stage under way.
	read func()
}

// write stores one source in the way its kind calls for.
func (c *collector) write(ctx context.Context, source stream.Source) error {
	if source.Whole {
		alone, err := c.alone(ctx, source)
		if err != nil {
			return err
		}
		if alone {
			return c.replace(ctx, source)
		}
	}
	if !source.Whole && source.ReadOn != nil {
		return c.readOn(ctx, source)
	}
	return c.grow(ctx, source)
}

// alone tells whether a whole source is the only copy of its session there
// has been, and remembers the answer before anything is written.
func (c *collector) alone(
	ctx context.Context, source stream.Source,
) (bool, error) {
	name := wholePrefix + source.Session.Key
	held, err := c.mark(ctx, name)
	own := "=" + source.Origin
	switch {
	case err != nil:
		return false, err
	case held == "":
		return true, c.setMark(ctx, name, own)
	case held == own || held == shared:
		return held == own, nil
	}
	return false, c.setMark(ctx, name, shared)
}

// replace swaps a whole source in as it is read, or leaves what is stored
// alone if any of it cannot be read.
func (c *collector) replace(ctx context.Context, source stream.Source) error {
	r := &replacing{ctx: ctx, source: source.Items,
		done: measure.Stage(ctx, "read")}
	if source.Account != nil {
		r.keys = map[string]bool{}
	}
	added, err := c.store.ReplaceFrom(ctx, source.Session, r.items)
	r.done()
	if err != nil {
		return err
	}
	c.report.Added += added
	measure.Add(ctx, "items", int64(r.read))
	c.report.Replaced += r.events
	if r.keys == nil {
		return nil
	}
	return c.replaced(ctx, source, r.keys, added)
}

// replacing is a whole source on its way into the store. It is read and put
// by turns, and each is timed apart.
type replacing struct {
	ctx    context.Context
	source iter.Seq2[stream.Item, error]
	// done ends the stage under way.
	done func()
	// read counts the items, and events those that are not names.
	read, events int
	// keys, when an account is kept, are those of the items.
	keys map[string]bool
}

// turn ends the stage under way and begins another.
func (r *replacing) turn(to string) {
	r.done()
	r.done = measure.Stage(r.ctx, to)
}

// items gives the source's items, or the error that stopped it.
func (r *replacing) items(yield func(stream.Item, error) bool) {
	for item, err := range r.source {
		r.turn("put")
		if err != nil {
			yield(stream.Item{}, fmt.Errorf("read: %w", err))
			return
		}
		r.read++
		if r.keys != nil {
			r.keys[item.Key] = true
		}
		if !item.Event.HasName() {
			r.events++
		}
		more := yield(item, nil)
		r.turn("read")
		if !more {
			return
		}
	}
	r.turn("put")
}

// grow puts a source a batch at a time.
func (c *collector) grow(ctx context.Context, source stream.Source) error {
	b, err := c.take(ctx, source, source.Items)
	if err != nil {
		return err
	}
	if b.accounted {
		return c.last(ctx, b, source)
	}
	return c.empty(ctx, b)
}

// take reads items into batches, putting each as it fills, and returns
// with the last still held. What was read before an error is put too, or
// a session with a bad end would never have its start stored.
func (c *collector) take(ctx context.Context, source stream.Source,
	items iter.Seq2[stream.Item, error]) (*batch, error) {
	b := &batch{session: source.Session, read: measure.Stage(ctx, "read"),
		accounted: source.Account != nil}
	for item, err := range items {
		if err != nil {
			failed := fmt.Errorf("read: %w", err)
			return nil, errors.Join(failed, c.empty(ctx, b))
		}
		if err := c.add(ctx, b, item); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// add takes an item into the batch, putting what is held first if there is
// no room. A large item is put at once, not kept while the next is read.
func (c *collector) add(
	ctx context.Context, b *batch, item stream.Item,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n := size(item)
	full := len(b.items) == maxItems || b.bytes+n > maxBytes
	if full && len(b.items) > 0 {
		if err := c.empty(ctx, b); err != nil {
			return err
		}
	}
	b.items, b.bytes = append(b.items, item), b.bytes+n
	if b.bytes > maxBytes {
		return c.empty(ctx, b)
	}
	return nil
}

// empty puts the batch, timing that apart from the reading around it.
func (c *collector) empty(ctx context.Context, b *batch) error {
	b.read()
	err := c.flush(ctx, b)
	b.read = measure.Stage(ctx, "read")
	return err
}

// flush puts what the batch holds and empties it, letting go of the items
// so that they can be collected.
func (c *collector) flush(ctx context.Context, b *batch) error {
	if len(b.items) == 0 && b.sent {
		return nil
	}
	defer measure.Stage(ctx, "put")()
	measure.Add(ctx, "items", int64(len(b.items)))
	added, err := c.store.Put(ctx, b.session, b.items)
	if err != nil {
		return err
	}
	if err := c.checked(ctx, b, added); err != nil {
		return err
	}
	c.report.Added += added
	clear(b.items)
	b.items, b.bytes, b.sent = b.items[:0], 0, true
	return nil
}

// size is roughly how much memory an item holds.
func size(item stream.Item) int {
	return overhead + proto.Size(item.Event) + len(item.Key) +
		len(item.Medium)
}
