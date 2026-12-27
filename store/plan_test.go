// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// populate fills the tables well past the size where reading all of one is
// cheapest: many sessions, each with a name and some events.
const populate = `
INSERT INTO sessions
	(key, platform, native, parent, about, about_title, called)
SELECT convert_to('s' || i, 'UTF8'), 'claude',
	convert_to('n' || i, 'UTF8'), '', '', '', convert_to('agent' || i, 'UTF8')
FROM generate_series(1, 2000) i;
INSERT INTO events (ref, at, kind, role, medium, block, start, length)
SELECT substring(sha256(convert_to('e' || i, 'UTF8')) from 1 for 16),
	timestamptz '2001-02-03 00:00Z' + i * interval '1 second',
	CASE WHEN i % 5000 = 0 THEN 500 ELSE 102 END,
	CASE WHEN i % 5000 = 0 THEN NULL WHEN i % 100 = 0 THEN 1 ELSE 2 END,
	'', 1, 0, 0
FROM generate_series(1, 100000) i;
INSERT INTO places (event, sid, position, line)
SELECT id, 1 + id % 2000, id, id FROM events;
ANALYZE sessions, events, places;`

// plan is how the server would run a select.
func plan(t *testing.T, s *Store, sql string, args []any) string {
	t.Helper()
	rows, err := s.pool.Query(t.Context(), "EXPLAIN "+sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out.WriteString(line + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// uses checks that a plan reads each index named, and no table whole.
func uses(t *testing.T, what, plan string, indexes ...string) {
	t.Helper()
	for _, index := range indexes {
		if !strings.Contains(plan, index) {
			t.Errorf("%s does not use %s:\n%s", what, index, plan)
		}
	}
	if strings.Contains(plan, "Seq Scan") {
		t.Errorf("%s reads a whole table:\n%s", what, plan)
	}
}

// spanPlan plans a span's two selects: the sessions, then their events.
func spanPlan(t *testing.T, s *Store, span stream.Span) (who, what string) {
	t.Helper()
	sql, args := sessionsQuery(span)
	who = plan(t, s, sql, args)
	tx, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	sc, err := follow(t.Context(), tx, span)
	if err != nil {
		t.Fatal(err)
	}
	sql, args = sc.spanQuery(span, 100)
	return who, plan(t, s, sql, args)
}

// full is the filled tables, made once for every test that plans on them,
// since none of those writes.
var full struct {
	sync.Once
	url string
}

// populated is a store on the filled tables.
func populated(t *testing.T) *Store {
	t.Helper()
	full.Do(func() {
		url := pgtest.Fresh(t)
		open(t, url).Close()
		pgtest.Execute(t, url, populate)
		full.url = url
	})
	return open(t, full.url)
}

// TestPlansUseIndexes asks how lookups by name and time would run.
//
//	tests: sessionsQuery, scope.spanQuery
//	behaviour: plans lookups by name and time on indexes
//	ft:id=karl.store.plan.plans_use_indexes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestPlansUseIndexes(t *testing.T) {
	t.Parallel()
	s := populated(t)
	one := stream.Span{Who: called("agent7")}
	who, what := spanPlan(t, s, one)
	uses(t, "the sessions of a name", who, "sessions_called")
	uses(t, "one session by name", what, "places_session")
	one.Who = append(one.Who, called("agent8")...)
	_, what = spanPlan(t, s, one)
	uses(t, "two names", what, "places_session")
	hour := stream.Span{From: minute(0), To: minute(5), Subs: true}
	_, what = spanPlan(t, s, hour)
	uses(t, "a forum between two times", what, "events_at")
	one.Subs = true
	sql, args := sessionsQuery(one)
	uses(t, "subagents", plan(t, s, sql, args), "sessions_parent")
}

// TestShortNamesUseIndexes asks how lookups by a short name would run.
//
//	tests: refRange, Store.Refs, Store.Identify
//	behaviour: plans lookups by a short ref, a neighbour, a cite or an id on indexes
//	ft:id=karl.store.plan.short_names_use_indexes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestShortNamesUseIndexes(t *testing.T) {
	t.Parallel()
	s := populated(t)
	low, high, err := refRange("00ab")
	if err != nil {
		t.Fatal(err)
	}
	uses(t, "refs", plan(t, s, byRef, []any{low, high, 5}), "events_ref_key")
	uses(t, "around", plan(t, s, around, []any{500, 3}), "places_session")
	cited := []any{[]byte("n7"), []byte("n7\xff")}
	uses(t, "a cited session",
		plan(t, s, byNative, cited), "sessions_native")
	uses(t, "a session by its key",
		plan(t, s, byKey, []any{[]byte("s7")}), "sessions_key_key")
	for _, platform := range []string{"", "claude"} {
		args := append(cited, []byte(platform), identityMost)
		uses(t, "sessions by an id",
			plan(t, s, byTheirID, args), "sessions_native")
	}
}

// TestForumPlansUseIndexes asks how a forum would run, where no list of
// sessions narrows it and only an index on events can.
//
//	tests: scope.spanQuery, scope.latestQuery
//	behaviour: plans a forum on an index of events
//	ft:id=karl.store.plan.forum_plans_use_indexes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestForumPlansUseIndexes(t *testing.T) {
	t.Parallel()
	s := populated(t)
	cases := map[string]stream.Span{
		"events_at":   {},
		"events_kind": {Kinds: []stream.Kind{stream.Finding}},
		"events_role": {Roles: []vulturev1.Role{vulturev1.Role_ROLE_USER}},
	}
	for index, span := range cases {
		sc, err := follow(t.Context(), nil, span)
		if err != nil {
			t.Fatal(err)
		}
		sql, args := sc.spanQuery(span, 100)
		uses(t, "a forum", plan(t, s, sql, args), index)
		sql, args = sc.latestQuery(span, 100)
		uses(t, "the latest of a forum", plan(t, s, sql, args), index)
	}
}

// TestWritingDoesNotWalkTheStore plans what a Put runs for every chunk, on
// a full store. Each must go straight to the refs given.
//
//	tests: Store.Put
//	behaviour: plans what a write reads for each chunk on the refs index
//	ft:id=karl.store.plan.writing_does_not_walk_the_store
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestWritingDoesNotWalkTheStore(t *testing.T) {
	t.Parallel()
	s := populated(t)
	var refs [][]byte
	for i := range 500 {
		refs = append(refs, refOf(fmt.Sprintf("e%d", i+1)))
	}
	uses(t, "the times of a chunk",
		plan(t, s, stretch, []any{7, refs}), "events_ref_key")
	uses(t, "the refs stored",
		plan(t, s, storedRefs, []any{refs}), "events_ref_key")
	uses(t, "the refs a session has placed",
		plan(t, s, placedRefs, []any{7, refs}),
		"events_ref_key", "places_pkey")
}

// TestHeldStartsFromTheRefs plans the two counts of what a session holds.
// Each must look up the refs given, and not walk what the session holds.
//
//	tests: Store.Held, closingPut.write
//	behaviour: counts what is held from the refs, not through the session
//	ft:id=karl.store.plan.held_starts_from_the_refs
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestWhatASessionHoldsIsItsOwn
//	added: 2026-12-23
func TestHeldStartsFromTheRefs(t *testing.T) {
	t.Parallel()
	s := populated(t)
	refs := make([][]byte, 50)
	for i := range refs {
		refs[i] = refOf(fmt.Sprintf("e%d", i+1))
	}
	for sql, session := range map[string]any{
		heldByKey: []byte("s7"), heldBySid: 7} {
		got := plan(t, s, sql, []any{session, refs})
		uses(t, "a count of what is held", got, "events_ref_key",
			"places_pkey")
		if strings.Contains(got, "places_session") {
			t.Errorf("a count walks the session:\n%s", got)
		}
	}
}

// behind fills two sessions, and takes statistics when only the first is
// there.
const behind = `
ALTER TABLE events SET (autovacuum_enabled = false);
ALTER TABLE places SET (autovacuum_enabled = false);
INSERT INTO events (ref, at, kind, role, medium, block, start, length)
SELECT substring(sha256(convert_to('e' || i, 'UTF8')) from 1 for 16),
	timestamptz '2001-02-03 00:00Z', 102, 2, '', 1, 0, 0
FROM generate_series(1, 2000) i;
INSERT INTO places (event, sid, position, line)
SELECT id, 1, id, id FROM events;
ANALYZE events, places;
INSERT INTO events (ref, at, kind, role, medium, block, start, length)
SELECT substring(sha256(convert_to('e' || i, 'UTF8')) from 1 for 16),
	timestamptz '2001-02-03 00:00Z', 102, 2, '', 1, 0, 0
FROM generate_series(2001, 30000) i;
INSERT INTO places (event, sid, position, line)
SELECT id, 2, id, id FROM events WHERE id > 2000;`

// TestHeldStartsFromTheRefsBeforeStatisticsDo plans the counts for a
// session added since the tables were last looked at.
//
//	tests: Store.Held, closingPut.write
//	behaviour: does not walk a session that the statistics have not seen
//	ft:id=karl.store.plan.held_before_statistics
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestHeldStartsFromTheRefs
//	added: 2026-12-23
func TestHeldStartsFromTheRefsBeforeStatisticsDo(t *testing.T) {
	t.Parallel()
	url := pgtest.Fresh(t)
	s := open(t, url)
	pgtest.Execute(t, url, behind)
	refs := make([][]byte, 50)
	for i := range refs {
		refs[i] = refOf(fmt.Sprintf("e%d", i+2001))
	}
	got := plan(t, s, heldBySid, []any{2, refs})
	uses(t, "a count of a new session", got, "places_pkey")
	if strings.Contains(got, "places_session") {
		t.Errorf("a count walks the session:\n%s", got)
	}
}
