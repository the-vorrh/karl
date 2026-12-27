// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// limit stands for the minute a transaction may sit idle, short enough to
// wait out in a test.
const limit = 400 * time.Millisecond

// TestPausesAgainstTheIdleLimit replaces from sources that pause, on
// connections whose idle limit is short.
//
//	tests: Store.ReplaceFrom
//	behaviour: ends a replace only when one pause in it passes the limit
//	ft:id=karl.store.idle.pauses
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=timing;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestPausesAgainstTheIdleLimit(t *testing.T) {
	t.Parallel()
	long, short := limit*3/2, limit/4
	for name, c := range map[string]struct {
		pauses []time.Duration
		ends   bool
	}{
		// The first is read before the transaction is begun.
		"before it begins": {[]time.Duration{long}, false},
		"many short": {[]time.Duration{0, short, short, short, short,
			short}, false},
		"one long": {[]time.Duration{0, 0, long}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := limited(t)
			_, err := s.ReplaceFrom(t.Context(), sess("a"),
				pausing(lines("new", 7), c.pauses))
			// An ended connection shows as whatever fails next.
			if (err != nil) != c.ends {
				t.Fatalf("got %v", err)
			}
			want := []string{"new:1", "new:2", "new:3", "new:4", "new:5",
				"new:6", "new:7"}
			if c.ends {
				want = []string{"old:1", "old:2"}
			}
			keys(t, all(t, s), want...)
		})
	}
}

// limited is a store with the short limit, holding two events, which takes
// a replace one item at a time.
func limited(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t)+
		"&idle_in_transaction_session_timeout=400ms")
	s.batch = 1
	put(t, s, 2, sess("a"), lines("old", 2)...)
	return s
}

// pausing gives items, pausing before those there are pauses for.
func pausing(
	items []stream.Item, pauses []time.Duration,
) func(func(stream.Item, error) bool) {
	return giving(items, func(i int) {
		if i < len(pauses) {
			time.Sleep(pauses[i])
		}
	}, nil)
}
