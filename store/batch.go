package store

// A replace takes its items as they are read, a batch at a time, so that
// what it holds does not grow with the session.

import (
	"iter"

	"github.com/the-vorrh/karl/stream"
	"google.golang.org/protobuf/proto"
)

const (
	// batchBytes is about how much of a session is held at once. An item
	// larger than this goes alone.
	batchBytes = 1 << 20
	// overhead stands for what an item costs beside its strings.
	overhead = 256
)

// batch is a run of a source's items, and where its first one comes.
type batch struct {
	first int
	items []stream.Item
}

// cutter gathers items until they are a batch.
type cutter struct {
	limit, count int
	held         batch
	bytes        int
	yield        func(batch, error) bool
}

// batches cuts items into runs of up to count items and about limit bytes.
// An error of the source ends them, and what was gathered is dropped.
func batches(
	items iter.Seq2[stream.Item, error], limit, count int,
) iter.Seq2[batch, error] {
	return func(yield func(batch, error) bool) {
		c := &cutter{limit: limit, count: count, yield: yield}
		for item, err := range items {
			if err != nil {
				yield(batch{}, err)
				return
			}
			if !c.take(item) {
				return
			}
		}
		c.send()
	}
}

// take adds an item, sending what is held first if there is no room, and
// reports whether more are wanted.
func (c *cutter) take(item stream.Item) bool {
	n := overhead + proto.Size(item.Event) + len(item.Key) +
		len(item.Medium)
	full := len(c.held.items) == c.count || c.bytes+n > c.limit
	if full && !c.send() {
		return false
	}
	c.held.items, c.bytes = append(c.held.items, item), c.bytes+n
	// A large item is not kept while the next is read.
	return c.bytes <= c.limit || c.send()
}

// send gives what is held, if anything, and lets it go.
func (c *cutter) send() bool {
	if len(c.held.items) == 0 {
		return true
	}
	if !c.yield(c.held, nil) {
		return false
	}
	next := c.held.first + len(c.held.items)
	clear(c.held.items)
	c.held, c.bytes = batch{next, c.held.items[:0]}, 0
	return true
}
