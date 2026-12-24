// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"testing"
	"time"
)

// clocked is an index whose clock the test turns, on a store with one
// event.
type clocked struct {
	*past
	r    *Recall
	path string
	at   time.Time
}

// timedBy makes one, and follows once, which writes the file.
func timedBy(t *testing.T) *clocked {
	t.Helper()
	c := &clocked{past: emptied(t), path: indexPath(t), at: base}
	c.put("asp one")
	c.r = c.open(t)
	follow(t, c.r)
	c.saved(t, "built", 1)
	return c
}

// open opens the index on the test's clock.
func (c *clocked) open(t *testing.T) *Recall {
	t.Helper()
	r, err := Open(context.Background(), c.store, c.path,
		Clock(func() time.Time { return c.at }))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// saved checks how far the file has got.
func (c *clocked) saved(t *testing.T, when string, want int64) {
	t.Helper()
	if _, last := onDisk(t, c.path); last != want {
		t.Errorf("%s: saved to %d, want %d", when, last, want)
	}
}

// TestSavedWhenDue follows small changes, which wait, and then lets time
// pass or changes much.
//
//	tests: Recall.due, Recall.keep, Clock
//	behaviour: saves once built, then when much changes or time passes
//	ft:id=karl.recall.save.due
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSavedWhenDue(t *testing.T) {
	t.Parallel()
	c := timedBy(t)
	c.put("asp two")
	c.at = c.at.Add(saveAfter - time.Second)
	follow(t, c.r)
	c.saved(t, "one event, too soon", 1)
	wants(t, c.r, "asp", "asp one", "asp two")
	c.at = c.at.Add(time.Second)
	follow(t, c.r)
	c.saved(t, "after a while", 2)
	c.put("asp three")
	follow(t, c.r)
	c.saved(t, "just saved", 2)
	c.r.few = 2
	c.put("asp four")
	follow(t, c.r)
	c.saved(t, "much changed", 4)
}

// TestClosed saves what was not yet written when closed, and leaves the
// file alone when nothing was.
//
//	tests: Recall.Close
//	behaviour: what was followed is on disk after Close
//	ft:id=karl.recall.save.closed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files;subprocess
//	ft:objective=none
//	ft:no-antitest=TestCrashed
//	added: 2026-12-23
func TestClosed(t *testing.T) {
	t.Parallel()
	c := timedBy(t)
	if err := c.r.Close(); err != nil {
		t.Fatal(err)
	}
	c.put("asp two")
	follow(t, c.r)
	end := child(t, c.path+".lock")
	if err := c.r.Close(); err != nil {
		t.Fatal(err)
	}
	c.saved(t, "another has the writing", 1)
	end()
	if err := c.r.Close(); err != nil {
		t.Fatal(err)
	}
	c.saved(t, "closed", 2)
	wants(t, c.open(t), "asp", "asp one", "asp two")
}

// TestClosedBehind closes an index that another has since saved further
// than, and whose lock cannot be taken.
//
//	tests: Recall.Close
//	behaviour: never writes over a file that has got further
//	anti-test of: TestClosed
//	ft:id=karl.recall.save.closed_behind
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestClosedBehind(t *testing.T) {
	t.Parallel()
	c := timedBy(t)
	c.put("asp two")
	follow(t, c.r)
	other := c.open(t)
	c.put("asp three")
	c.at = c.at.Add(saveAfter)
	follow(t, other)
	c.saved(t, "the other", 3)
	if err := c.r.Close(); err != nil {
		t.Fatal(err)
	}
	c.saved(t, "closed behind it", 3)
	c.r.path += "/under/a/file"
	if err := c.r.Close(); err == nil {
		t.Error("closed with no lock to take")
	}
}

// TestCrashed drops an index without closing it. The next one takes up from
// what was last written, and answers as the lost one did.
//
//	tests: Open, Follow
//	behaviour: a crash costs only the following since the last save
//	ft:id=karl.recall.save.crashed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSavedWhenDue
//	added: 2026-12-23
func TestCrashed(t *testing.T) {
	t.Parallel()
	c := timedBy(t)
	c.put("asp two")
	c.in("two", "asp three")
	follow(t, c.r)
	c.saved(t, "not due", 1)
	next := c.open(t)
	follow(t, next)
	wants(t, next, "asp", "asp one", "asp three", "asp two")
	if got := find(t, next, "asp", 9).Total; got != 3 {
		t.Error("found", got)
	}
}
