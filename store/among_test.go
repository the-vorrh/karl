// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"pgregory.net/rapid"
)

// worldNames are the names a made up world gives, one of them none.
var worldNames = []string{"", "ada", "bo", "Ada"}

// worldKinds and worldRoles are what its events are.
var (
	worldKinds = []stream.Kind{
		stream.Turn(vulturev1.TurnKind_TURN_KIND_TYPED), stream.Call,
		stream.Finding, stream.Name,
	}
	worldRoles = []vulturev1.Role{vulturev1.Role_ROLE_USER,
		vulturev1.Role_ROLE_ASSISTANT, vulturev1.Role_ROLE_SYSTEM}
)

// worldItem is one of a shared pool, so that sessions often hold the same
// ones. Some have no time, and times fall in several months.
func worldItem(n, position int) stream.Item {
	key := fmt.Sprintf("e%d", n)
	var in stream.Item
	switch n % 3 {
	case 0:
		role := worldRoles[n%7%3]
		in = eventAt(key, position, said(key, role, position))
	case 1:
		in = calls(key, position)
	default:
		in = gap(key, position)
	}
	in.Time = time.Time{}
	if n%6 != 0 {
		in.Time = base.AddDate(0, n%4, n%5)
	}
	return in
}

// worlds are those made, by seed. Every test that reads one only reads, so
// each is made once.
var worlds struct {
	sync.Mutex
	url map[uint64]string
}

// seeds is how many worlds the comparisons are made over.
const seeds = 2

// world is a store with sessions of every sort: subagents, forks, two
// platforms, names shared, renamed and missing.
func world(t *testing.T, seed uint64) *Store {
	t.Helper()
	worlds.Lock()
	defer worlds.Unlock()
	if url := worlds.url[seed]; url != "" {
		return open(t, url)
	}
	url := pgtest.Fresh(t)
	fillWorld(t, open(t, url), seed)
	if worlds.url == nil {
		worlds.url = map[uint64]string{}
	}
	worlds.url[seed] = url
	return open(t, url)
}

// fillWorld puts a world's sessions into a store.
func fillWorld(t *testing.T, s *Store, seed uint64) {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 1))
	for i := range 12 {
		session := sess(fmt.Sprintf("s%d", i))
		session.Platform = []string{"claude", "codex"}[r.IntN(2)]
		if i > 2 && r.IntN(2) == 0 {
			session.About.SetParentSession(fmt.Sprintf("id-s%d", r.IntN(i)))
		}
		items := []stream.Item{named(fmt.Sprintf("n%d", i), 90,
			worldNames[r.IntN(4)])}
		for p, n := range r.Perm(40)[:r.IntN(12)] {
			items = append(items, worldItem(n, p+1))
		}
		if _, err := s.Put(t.Context(), session, items); err != nil {
			t.Fatal(err)
		}
	}
}

// some draws a few of the values, often none.
func some[T any](r *rapid.T, label string, values []T) []T {
	return rapid.SliceOfN(rapid.SampledFrom(values), 0, 2).Draw(r, label)
}

// anySpan draws a span over a world.
func anySpan(r *rapid.T) stream.Span {
	whos := []stream.Who{{Session: "s0"}, {Session: "s3"}, {Session: "s7"},
		{Session: "none"}, {Name: "ada"}, {Name: "bo"}, {Name: "Ada"}}
	span := stream.Span{
		Who: some(r, "who", whos), Subs: rapid.Bool().Draw(r, "subs"),
		Kinds: some(r, "kinds", worldKinds),
		Roles: some(r, "roles", worldRoles),
	}
	if rapid.IntRange(0, 2).Draw(r, "from?") == 0 {
		span.From = base.AddDate(0, rapid.IntRange(0, 3).Draw(r, "from"), 2)
	}
	if rapid.IntRange(0, 2).Draw(r, "to?") == 0 {
		span.To = base.AddDate(0, rapid.IntRange(0, 4).Draw(r, "to"), 1)
	}
	return span
}

// tallyByHand counts events the slow way, from who holds each and which of
// those sessions the span follows.
func tallyByHand(events []Stored, followed map[string]bool) Tally {
	who, months, platforms := counter{}, map[int]int{}, counter{}
	for _, e := range events {
		names, places := map[string]bool{}, map[string]bool{}
		for _, h := range e.Held {
			if followed[h.Session.Key] {
				names[h.Name], places[h.Session.Platform] = true, true
			}
		}
		for name := range names {
			who[name]++
		}
		for platform := range places {
			platforms[platform]++
		}
		month := 0
		if !e.Time.IsZero() {
			month = e.Time.Year()*12 + int(e.Time.Month()) - 1
		}
		months[month]++
	}
	return tallies{who, platforms, months}.tally()
}

// followedKeys are the keys of the sessions a span follows.
func followedKeys(t *testing.T, s *Store, span stream.Span) map[string]bool {
	t.Helper()
	span.From, span.To = time.Time{}, time.Time{}
	span.Kinds, span.Roles = nil, nil
	only := map[string]bool{}
	rows, err := s.pool.Query(t.Context(), `SELECT key, parent = ''
		FROM sessions`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var key string
		var top bool
		if err := rows.Scan(into(&key), &top); err != nil {
			t.Fatal(err)
		}
		only[key] = len(span.Who) == 0 && (span.Subs || top)
	}
	markAsked(t, s, span, only)
	return only
}

// markAsked adds the sessions a span's Who leads to.
func markAsked(
	t *testing.T, s *Store, span stream.Span, only map[string]bool,
) {
	t.Helper()
	if len(span.Who) == 0 {
		return
	}
	sql, args := sessionsQuery(span)
	rows, err := s.pool.Query(t.Context(), `SELECT key FROM sessions
		WHERE sid IN (`+sql+`)`, args...)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var key string
		if err := rows.Scan(into(&key)); err != nil {
			t.Fatal(err)
		}
		only[key] = true
	}
}

// agree checks Among against an unlimited Span, given ids in some order
// with repeats and strangers among them.
func agree(t *testing.T, r *rapid.T, s *Store, ids []int64) {
	span := anySpan(r)
	got := spanned(t, s, span)
	in := map[int64]bool{}
	for _, e := range got {
		in[e.ID] = true
	}
	asked := rapid.Permutation(append(ids, 0, -5, 1<<40)).Draw(r, "ids")
	asked = append(asked, asked[:len(asked)/3]...)
	var want []int64
	for _, id := range asked {
		if in[id] {
			want, in[id] = append(want, id), false
		}
	}
	kept, tally, err := s.Among(t.Context(), asked, span)
	if err != nil {
		r.Fatal(err)
	}
	if !slices.Equal(kept, want) {
		r.Fatalf("span %+v: kept %v, want %v", span, kept, want)
	}
	byHand := tallyByHand(got, followedKeys(t, s, span))
	if fmt.Sprint(tally) != fmt.Sprint(byHand) {
		r.Fatalf("span %+v: tally %v, want %v", span, tally, byHand)
	}
}

// TestAmongAgreesWithSpan compares the two over made up worlds and spans.
//
//	tests: Store.Among, Store.Span
//	behaviour: keeps and tallies as an unlimited span would
//	ft:id=karl.store.among.among_agrees_with_span
//	ft:role=property
//	ft:inputs=seeded-rng:pcg
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAmongAgreesWithSpan(t *testing.T) {
	t.Parallel()
	for seed := range uint64(seeds) {
		s := world(t, seed)
		var ids []int64
		for _, e := range all(t, s) {
			ids = append(ids, e.ID)
		}
		rapid.Check(t, func(r *rapid.T) {
			agree(t, r, s, slices.Clone(ids))
		})
	}
}

// counted is events held by named, unnamed and forked sessions, the names
// being events too.
func counted(t *testing.T) (*Store, []int64) {
	s := open(t, pgtest.Fresh(t))
	codex := func(key string) stream.Session {
		c := sess(key)
		c.Platform = "codex"
		return c
	}
	untimed, march := item("e2", 2), item("e3", 3)
	untimed.Time, march.Time = time.Time{}, base.AddDate(0, 1, 0)
	put(t, s, 3, sess("a"), item("e1", 1), untimed, named("na", 9, "ada"))
	put(t, s, 0, sess("b"), item("e1", 1), named("na", 9, "ada"))
	put(t, s, 2, codex("c"), item("e1", 1), march, named("nc", 9, "bo"))
	put(t, s, 0, codex("d"), march)
	var ids []int64
	for _, e := range all(t, s) {
		if stream.KindOf(e.Event) != stream.Name {
			ids = append(ids, e.ID)
		}
	}
	return s, ids
}

// TestAmongTally counts an event once under each name, month and platform.
//
//	tests: Store.Among
//	behaviour: counts an event once under each name, month and platform
//	ft:id=karl.store.among.among_tally
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestAmongTally(t *testing.T) {
	t.Parallel()
	s, ids := counted(t)
	asked := []int64{ids[2], ids[0], 99, ids[1], ids[0]}
	kept, tally, err := s.Among(t.Context(), asked, stream.Span{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(kept, []int64{ids[2], ids[0], ids[1]}) {
		t.Errorf("kept %v of %v", kept, asked)
	}
	want := Tally{
		Who:       []Count{{"ada", 2}, {"bo", 2}, {"", 1}},
		Months:    []Count{{"", 1}, {"2001-02", 1}, {"2001-03", 1}},
		Platforms: []Count{{"claude", 2}, {"codex", 2}},
	}
	if fmt.Sprint(tally) != fmt.Sprint(want) {
		t.Errorf("tally %v, want %v", tally, want)
	}
	_, tally, err = s.Among(t.Context(), ids, stream.Span{Who: called("ada")})
	if err != nil || fmt.Sprint(tally.Who) != "[{ada 2}]" {
		t.Errorf("among ada: %v, %v", tally.Who, err)
	}
}

// TestAmongNothing is content with no ids, or none that are stored.
//
//	tests: Store.Among
//	behaviour: gives nothing for no ids or unknown ones
//	anti-test of: TestAmongTally
//	ft:id=karl.store.among.among_nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestAmongNothing(t *testing.T) {
	t.Parallel()
	s, _ := counted(t)
	for _, ids := range [][]int64{nil, {}, {0, 99}} {
		kept, tally, err := s.Among(t.Context(), ids, stream.Span{})
		if err != nil || len(kept) != 0 || len(tally.Who) != 0 ||
			len(tally.Months) != 0 || len(tally.Platforms) != 0 {
			t.Errorf("of %v: %v, %v, %v", ids, kept, tally, err)
		}
	}
}
