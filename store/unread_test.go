// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"fmt"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// TestASharedEventCountsOnceAtTheEnds tallies part of a day, which is read
// from the events, for an event two sessions hold, of one agent and of two.
//
//	tests: Store.Latest
//	behaviour: counts a shared event once for each agent that holds it
//	ft:id=karl.store.tally.shared_at_the_ends
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestASharedEventCountsOnceAtTheEnds(t *testing.T) {
	t.Parallel()
	for other, want := range map[string]string{
		"ada": "ada:1", "bo": "ada:1 bo:1",
	} {
		s := open(t, pgtest.Fresh(t))
		shared := item("x", 3)
		put(t, s, 2, sess("a"), named("na", 1, "ada"), shared)
		put(t, s, 1, sess("b"), named("nb", 1, other), shared)
		_, got := latestOf(t, s, stream.Span{From: minute(2)}, 9)
		var said []string
		for _, c := range got.Who {
			said = append(said, fmt.Sprintf("%s:%d", c.Value, c.N))
		}
		if have := strings.Join(said, " "); have != want {
			t.Errorf("with %s: counted %q", other, have)
		}
	}
}

// TestAReadThatFailsPartWay makes a row that cannot be read among those of
// a session's holdings.
//
//	tests: Store.Holdings
//	behaviour: fails when a row cannot be read, and gives none of the rest
//	ft:id=karl.store.fault.unreadable_row
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAReadThatFailsPartWay(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	put(t, s, 2, sess("a"), lines("x", 2)...)
	for _, spoil := range []string{
		`ALTER TABLE places DROP CONSTRAINT places_pkey`,
		`ALTER TABLE places ALTER COLUMN event DROP NOT NULL`,
		`INSERT INTO places VALUES (NULL, 1, 9, 9)`,
	} {
		pgtest.Execute(t, url, spoil)
	}
	held, err := s.Holdings(t.Context(), []int64{1})
	if err == nil || held != nil {
		t.Errorf("got %v, %v", held, err)
	}
}
