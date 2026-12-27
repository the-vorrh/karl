// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// TestAForumListsNoSessions asks what a forum is read with. Listing its
// sessions instead would give the same events, and hand nearly every
// session there is to each query.
//
//	tests: follow, scope.spanQuery, scope.latestQuery
//	behaviour: reads a forum with no list of sessions, and others with one
//	ft:id=karl.store.plan.a_forum_lists_no_sessions
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestAForumListsNoSessions(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 1, sess("a"), item("x", 1))
	put(t, s, 1, sub("b", "id-a"), item("y", 2))
	tx, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, c := range []struct {
		span   stream.Span
		listed int
	}{
		{stream.Span{}, 0}, {stream.Span{Subs: true}, 0},
		{stream.Span{Who: of("a")}, 1},
		{stream.Span{Who: of("a"), Subs: true}, 2},
	} {
		sc, err := follow(t.Context(), tx, c.span)
		if err != nil || len(sc.sids) != c.listed {
			t.Fatalf("%+v follows %v, %v", c.span, sc.sids, err)
		}
		_, span := sc.spanQuery(c.span, 9)
		_, last := sc.latestQuery(c.span, 9)
		// A forum's one argument is the limit.
		if forum := c.listed == 0; forum != (len(span) == 1) ||
			forum != (len(last) == 1) {
			t.Errorf("%+v is asked with %v and %v", c.span, span, last)
		}
	}
}
