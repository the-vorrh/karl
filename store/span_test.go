// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// uneven is one session whose times disagree with its positions, with one
// event that has no time, and a name, which has none either.
func uneven(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t))
	items := lines("x", 4)
	items[1].Time = minute(10)
	items[2].Time = time.Time{}
	slices.Reverse(items)
	put(t, s, 5, sess("a"), append(items, named("n", 5, "ada"))...)
	return s
}

// TestSpanOfOneSession reads it by position, unless times limit it.
//
//	tests: Store.Span
//	behaviour: orders one session by position unless times limit it
//	ft:id=karl.store.span.span_of_one_session
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSpanOfOneSession(t *testing.T) {
	t.Parallel()
	s := uneven(t)
	for _, who := range [][]stream.Who{of("a"), called("ada"), of("a", "a")} {
		keys(t, spanned(t, s, stream.Span{Who: who}),
			"x:1", "x:2", "x:3", "x:4")
		keys(t, spanned(t, s, stream.Span{Who: who, From: base}),
			"x:1", "x:4", "x:2")
		keys(t, spanned(t, s, stream.Span{Who: who, To: minute(99)}),
			"x:1", "x:4", "x:2")
	}
	keys(t, spanned(t, s, stream.Span{}), "x:1", "x:4", "x:2", "x:3")
}

// TestSpanTies orders equal times by session and then by position.
//
//	tests: Store.Span
//	behaviour: orders equal times by session and then position
//	ft:id=karl.store.span.span_ties
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestSpanTies(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	at := func(key string, position int, when time.Time) stream.Item {
		in := item(key, position)
		in.Time = when
		return in
	}
	put(t, s, 3, sess("a"), at("a2", 2, base), at("a1", 1, base),
		at("a3", 3, time.Time{}))
	put(t, s, 3, sess("b"), at("b2", 2, base), at("b1", 1, base),
		at("b0", 9, minute(-1)))
	keys(t, spanned(t, s, stream.Span{}),
		"b0", "a1", "a2", "b1", "b2", "a3")
	keys(t, spanned(t, s, stream.Span{Who: of("b", "a")}),
		"b0", "a1", "a2", "b1", "b2", "a3")
	got, err := s.Span(t.Context(), stream.Span{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	keys(t, got, "b0", "a1")
	got, err = s.Span(t.Context(), stream.Span{}, -1)
	if err != nil || len(got) != 0 {
		t.Errorf("a limit below one gave %v, %v", got, err)
	}
}

// TestSpanBounds includes From and not To, as stored times compare.
//
//	tests: Store.Span
//	behaviour: takes in From and leaves out To
//	ft:id=karl.store.span.span_bounds
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSpanBounds(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 4, sess("a"), lines("x", 4)...)
	cases := []struct {
		from, to time.Time
		want     []string
	}{
		{minute(2), minute(4), []string{"x:2", "x:3"}},
		{minute(2).Add(1), minute(4).Add(1), []string{"x:3", "x:4"}},
		{minute(4), time.Time{}, []string{"x:4"}},
		{time.Time{}, minute(2), []string{"x:1"}},
		{minute(3), minute(3), nil},
	}
	for _, c := range cases {
		keys(t, spanned(t, s, stream.Span{From: c.from, To: c.to}), c.want...)
	}
}

// crowd is sessions named, renamed and titled alike, one of them a fork.
func crowd(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t))
	codex := sess("b")
	codex.Platform = "codex"
	title := vulturev1.NameKind_NAME_KIND_CUSTOM_TITLE
	put(t, s, 2, sess("a"), item("a1", 1), named("na", 90, "ada"))
	put(t, s, 2, codex, item("b1", 2), named("nb", 90, "ada"))
	put(t, s, 2, sess("c"), item("c1", 3), naming("nc", 90, title, "ada"))
	put(t, s, 3, sess("d"), item("d1", 4), named("nd", 90, "ada"),
		named("nd2", 91, "Ada"))
	put(t, s, 1, sess("e"), item("a1", 1), item("e2", 5))
	return s
}

// TestSpanByName follows the sessions called by a name now, never a title.
//
//	tests: Store.Span
//	behaviour: follows a present name and never a title
//	ft:id=karl.store.span.span_by_name
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSpanByName(t *testing.T) {
	t.Parallel()
	s := crowd(t)
	cases := []struct {
		who  []stream.Who
		want []string
	}{
		{called("ada"), []string{"a1", "b1"}},
		{called("Ada"), []string{"d1"}},
		{called("nobody"), nil},
		{append(called("ada"), of("c")...), []string{"a1", "b1", "c1"}},
		{[]stream.Who{{}}, nil},
		{of("ada"), nil},
		{nil, []string{"a1", "b1", "c1", "d1", "e2"}},
	}
	for _, c := range cases {
		keys(t, spanned(t, s, stream.Span{Who: c.who}), c.want...)
	}
}

// TestSpanSharedOnce gives an event two followed sessions hold just once,
// with both its holders.
//
//	tests: Store.Span
//	behaviour: gives a shared event once with both holders
//	ft:id=karl.store.span.span_shared_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestSpanSharedOnce(t *testing.T) {
	t.Parallel()
	s := crowd(t)
	for _, who := range [][]stream.Who{of("a", "e"), of("e", "a"), nil} {
		got := spanned(t, s, stream.Span{Who: who, From: base, To: minute(2)})
		keys(t, got, "a1")
		if len(got[0].Held) != 2 || got[0].Held[0].Name != "ada" {
			t.Errorf("held by %#v", got[0].Held)
		}
	}
}

// TestSpanKinds gives only the kinds asked for.
//
//	tests: Store.Span
//	behaviour: gives only the kinds asked for
//	ft:id=karl.store.span.span_kinds
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSpanKinds(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 3, sess("a"), item("x:1", 1), calls("x:2", 2), gap("x:3", 3))
	typed := stream.Turn(vulturev1.TurnKind_TURN_KIND_TYPED)
	for kinds, want := range map[*[]stream.Kind][]string{
		{}:                      {"x:1", "x:2", "x:3"},
		{stream.Call}:           {"x:2"},
		{stream.Finding, typed}: {"x:1", "x:3"},
		{stream.Refusal}:        nil,
	} {
		keys(t, spanned(t, s, stream.Span{Kinds: *kinds}), want...)
		keys(t, spanned(t, s, stream.Span{Who: of("a"), Kinds: *kinds}),
			want...)
	}
}

// family is sessions with every shape of parentage, each with an event of
// its own name, stored in this order.
func family(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t))
	stranger := sub("stranger", "id-root")
	stranger.Platform = "codex"
	twin, nameless := sess("twin2"), sess("nameless")
	twin.About.SetId("id-twin1")
	nameless.About.SetId("")
	sessions := []stream.Session{sess("root"), sub("child", "id-root"),
		sub("grand", "id-child"), sub("orphan", "id-gone"),
		sub("x", "id-y"), sub("y", "id-x"), sess("twin1"), twin,
		sub("both", "id-twin1"), stranger, nameless}
	for i, session := range sessions {
		put(t, s, 1, session, item(session.Key, i+1))
	}
	put(t, s, 1, sub("child", "id-root"), named("nk", 90, "kid"))
	return s
}

// TestSubagents leaves subagents out unless asked, and follows them to any
// depth when it is.
//
//	tests: Store.Span
//	behaviour: leaves subagents out unless asked, to any depth
//	ft:id=karl.store.span.subagents
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSubagents(t *testing.T) {
	t.Parallel()
	s := family(t)
	cases := []struct {
		who  []stream.Who
		subs bool
		want []string
	}{
		{nil, false, []string{"root", "twin1", "twin2", "nameless"}},
		{nil, true, []string{"root", "child", "grand", "orphan", "x", "y",
			"twin1", "twin2", "both", "stranger", "nameless"}},
		{of("root"), false, []string{"root"}},
		{of("root"), true, []string{"root", "child", "grand"}},
		{of("child"), false, []string{"child"}},
		{of("child"), true, []string{"child", "grand"}},
		{of("orphan"), false, []string{"orphan"}},
		{of("x"), true, []string{"x", "y"}},
		{of("twin1"), true, []string{"twin1", "both"}},
		{of("twin2"), true, []string{"twin2", "both"}},
		{of("nameless"), true, []string{"nameless"}},
		{called("kid"), false, nil},
		{called("kid"), true, []string{"child", "grand"}},
	}
	for _, c := range cases {
		keys(t, spanned(t, s, stream.Span{Who: c.who, Subs: c.subs}), c.want...)
	}
}

// TestSharedWithASubagent gives an event a parent and its subagent both
// hold once, whenever either of them is in the span.
//
//	tests: Store.Span
//	behaviour: gives an event shared with a subagent once
//	anti-test of: TestSubagents
//	ft:id=karl.store.span.shared_with_a_subagent
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestSharedWithASubagent(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	child := sub("child", "id-root")
	put(t, s, 1, child, item("shared", 1))
	put(t, s, 1, sess("root"), item("shared", 1), item("own", 2))
	for _, span := range []stream.Span{
		{}, {Subs: true}, {Who: of("root")}, {Who: of("root"), Subs: true},
		{Who: of("root", "child")},
	} {
		keys(t, spanned(t, s, span), "shared", "own")
	}
	keys(t, spanned(t, s, stream.Span{Who: of("child")}), "shared")
}

// side names the event on one side of a moment, or nothing.
func side(s *Stored) string {
	if s == nil {
		return ""
	}
	return keyOf(*s)
}

// nearby checks the events nearest a moment within a span.
func nearby(
	t *testing.T, s *Store,
	moment time.Time, span stream.Span, want [2]string,
) {
	t.Helper()
	before, after, err := s.Nearest(t.Context(), moment, span)
	if err != nil {
		t.Fatal(err)
	}
	if got := [2]string{side(before), side(after)}; got != want {
		t.Errorf("at %v in %v got %q, want %q", moment, span, got, want)
	}
}

// TestNearest checks each side of moments on, between and beyond events.
//
//	tests: Store.Nearest
//	behaviour: finds the events each side of a moment
//	ft:id=karl.store.span.nearest
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestNearest(t *testing.T) {
	t.Parallel()
	s := uneven(t)
	span := stream.Span{From: minute(50), To: minute(51)}
	nearby(t, s, time.Time{}, span, [2]string{"", "x:1"})
	nearby(t, s, minute(1), span, [2]string{"", "x:1"})
	nearby(t, s, minute(4), span, [2]string{"x:1", "x:4"})
	nearby(t, s, minute(4).Add(1), span, [2]string{"x:4", "x:2"})
	nearby(t, s, minute(4).Add(-1), span, [2]string{"x:1", "x:4"})
	nearby(t, s, minute(60), span, [2]string{"x:2", ""})
}

// TestNearestFollows keeps to who, subagents and kinds, and takes ties in
// the order of a span.
//
//	tests: Store.Nearest
//	behaviour: keeps the nearest events to who and what is asked
//	anti-test of: TestNearest
//	ft:id=karl.store.span.nearest_follows
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestNearestFollows(t *testing.T) {
	t.Parallel()
	s := family(t)
	nearby(t, s, minute(3), stream.Span{}, [2]string{"root", "twin1"})
	nearby(t, s, minute(3), stream.Span{Subs: true},
		[2]string{"child", "grand"})
	nearby(t, s, minute(3), stream.Span{Who: of("root")},
		[2]string{"root", ""})
	nearby(t, s, minute(3), stream.Span{Kinds: []stream.Kind{stream.Call}},
		[2]string{"", ""})
	tied := item("tied", 1)
	put(t, s, 1, sess("late"), tied)
	nearby(t, s, minute(1), stream.Span{}, [2]string{"", "root"})
	nearby(t, s, minute(1).Add(1), stream.Span{},
		[2]string{"tied", "twin1"})
}

// forked is a session, a fork of its start with an event of its own, and
// a session that must stay out.
func forked(t *testing.T) (*Store, map[string]int64) {
	s := open(t, pgtest.Fresh(t))
	items := lines("x", 7)
	slices.Reverse(items)
	put(t, s, 7, sess("a"), items...)
	put(t, s, 1, sess("b"), append(lines("x", 3), item("own", 4))...)
	put(t, s, 9, sess("c"), lines("other", 9)...)
	ids := map[string]int64{}
	for _, e := range all(t, s) {
		ids[keyOf(e)] = e.ID
	}
	return s, ids
}

// TestAround reads an event and its neighbours by position in each session
// that holds it, each event once.
//
//	tests: Store.Around
//	behaviour: reads neighbours in every holding session, each once
//	ft:id=karl.store.span.around
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAround(t *testing.T) {
	t.Parallel()
	s, ids := forked(t)
	want := map[int][]string{
		-1: {"x:3"},
		0:  {"x:3"},
		1:  {"x:2", "x:3", "x:4", "own"},
		50: {"x:1", "x:2", "x:3", "x:4", "x:5", "x:6", "x:7", "own"},
	}
	for events, expected := range want {
		got, err := s.Around(t.Context(), ids["x:3"], events)
		if err != nil {
			t.Fatal(err)
		}
		keys(t, got, expected...)
	}
	_, err := s.Around(t.Context(), 999999, 1)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id gave %v", err)
	}
}

// TestSpanRoles gives only the turns of those asked for, and nothing that
// is not a turn.
//
//	tests: Store.Span, Store.Nearest
//	behaviour: gives only the turns of the roles asked for
//	ft:id=karl.store.span.span_roles
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSpanRoles(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	user, agent := vulturev1.Role_ROLE_USER, vulturev1.Role_ROLE_ASSISTANT
	system := vulturev1.Role_ROLE_SYSTEM
	put(t, s, 4, sess("a"), item("x:1", 1),
		eventAt("x:2", 2, said("a", agent, 2)),
		eventAt("x:3", 3, said("s", system, 3)), calls("x:4", 4))
	cases := []struct {
		roles []vulturev1.Role
		want  []string
	}{
		{nil, []string{"x:1", "x:2", "x:3", "x:4"}},
		{[]vulturev1.Role{agent}, []string{"x:2"}},
		{[]vulturev1.Role{user, system}, []string{"x:1", "x:3"}},
		{[]vulturev1.Role{vulturev1.Role_ROLE_UNSPECIFIED}, nil},
	}
	for _, c := range cases {
		keys(t, spanned(t, s, stream.Span{Roles: c.roles}), c.want...)
	}
	only := stream.Span{Roles: []vulturev1.Role{agent}}
	nearby(t, s, minute(3), only, [2]string{"x:2", ""})
}

// TestOneSessionKeepsItsOwnOrder breaks ties by the followed session's own
// positions, though an earlier stored session holds them the other way.
//
//	tests: Store.Span, Store.Nearest
//	behaviour: breaks ties by the followed session's own positions
//	anti-test of: TestSpanTies
//	ft:id=karl.store.span.one_session_keeps_its_own_order
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestOneSessionKeepsItsOwnOrder(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	at := func(key string, position int) stream.Item {
		in := item(key, position)
		in.Time = base
		return in
	}
	put(t, s, 2, sess("early"), at("y", 1), at("x", 2))
	put(t, s, 1, sess("late"), at("x", 1), at("y", 2),
		named("n", 9, "ada"))
	for _, span := range []stream.Span{
		{Who: of("late")}, {Who: called("ada")}, {Who: of("late", "late")},
		{Who: of("late"), From: base}, {Who: of("late"), To: minute(1)},
	} {
		keys(t, spanned(t, s, span), "x", "y")
	}
	late := stream.Span{Who: of("late")}
	nearby(t, s, base, late, [2]string{"", "x"})
	nearby(t, s, minute(1), late, [2]string{"y", ""})
	keys(t, spanned(t, s, stream.Span{Who: of("early")}), "y", "x")
}
