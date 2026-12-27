// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
)

// TestReleaseEndsTheServerProcess asks which server process serves a store,
// releases it, and asks again.
//
//	tests: Store.Release
//	behaviour: drops its connections, and opens others when next asked
//	ft:id=karl.store.store.release
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-23
func TestReleaseEndsTheServerProcess(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t)+"&pool_max_conns=1")
	put(t, s, 1, sess("a"), item("x", 1))
	process := func() (pid int) {
		err := s.pool.QueryRow(t.Context(), "SELECT pg_backend_pid()").
			Scan(&pid)
		if err != nil {
			t.Fatal(err)
		}
		return pid
	}
	first, again := process(), process()
	s.Release()
	after := process()
	if again != first || after == first || len(all(t, s)) != 1 {
		t.Errorf("processes %d, %d then %d", first, again, after)
	}
}
