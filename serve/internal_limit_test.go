// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve

import (
	"runtime/debug"
	"testing"
)

// TestLimit gives a server a limit too high to be felt, which the process
// then keeps, and one with none, which leaves it.
//
//	tests: Server.limit
//	behaviour: the process is limited when a limit is set, and only then
//	ft:id=karl.serve.limit.memory
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;process-wide
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestLimit(t *testing.T) {
	before := debug.SetMemoryLimit(-1)
	collected := debug.SetGCPercent(100)
	defer func() {
		debug.SetMemoryLimit(before)
		debug.SetGCPercent(collected)
	}()
	(&Server{}).limit()
	if got := debug.SetMemoryLimit(-1); got != before {
		t.Error("limited without a limit:", got)
	}
	(&Server{config: Config{MemoryLimit: 1 << 62}}).limit()
	if got := debug.SetMemoryLimit(-1); got != 1<<62 {
		t.Error("limit:", got)
	}
}
