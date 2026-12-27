// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"runtime/debug"
	"testing"
)

// TestSeldomGivesWayAndPutsBack tries it over Go's own pace, over one that
// is higher and over none.
//
//	tests: seldom
//	behaviour: collects less often, never more often than was set, and puts back what was
//	ft:id=karl.cmd.seldom
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=env
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-27
func TestSeldomGivesWayAndPutsBack(t *testing.T) {
	first := debug.SetGCPercent(100)
	defer debug.SetGCPercent(first)
	for _, each := range []struct{ was, during int }{
		{100, lessOften}, {900, 900}, {-1, -1},
	} {
		debug.SetGCPercent(each.was)
		back := seldom()
		during := debug.SetGCPercent(each.during)
		back()
		after := debug.SetGCPercent(each.was)
		if during != each.during || after != each.was {
			t.Errorf("over %d: %d, then %d", each.was, during, after)
		}
	}
}
