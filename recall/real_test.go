// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

// These follow recall through a store as collect fills one, with sessions,
// names, forks and subagents.

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// karl is a real store, and an index of it.
type karl struct {
	url, path string
	store     *store.Store
	recall    *Recall
}

// real opens an empty store and an index of it.
func real(t *testing.T) *karl {
	t.Helper()
	url := pgtest.Fresh(t)
	s, err := store.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	path := filepath.Join(t.TempDir(), "index")
	return &karl{url: url, path: path, store: s, recall: opened(t, s, path)}
}

// session is one with a parent's platform id, or none.
func session(key, parent string) stream.Session {
	about := &vulturev1.Session{}
	about.SetId("id-" + key)
	if parent != "" {
		about.SetParentSession("id-" + parent)
	}
	return stream.Session{Key: key, Platform: "claude", About: about}
}

// line is an event at a position, so many minutes after base.
func line(key string, position int, e *vulturev1.Event) stream.Item {
	return stream.Item{Key: key, Time: at(position),
		Position: int64(position), Event: e}
}

// named gives a session its agent's name.
func named(name string) stream.Item {
	kind := vulturev1.NameKind_NAME_KIND_AGENT
	return stream.Item{Key: "name of " + name, Position: 1000,
		Event: vulturev1.Event_builder{Name: vulturev1.Name_builder{
			Kind: &kind, Text: &name}.Build()}.Build()}
}

// output is a tool's result.
func output(content string) *vulturev1.Event {
	return vulturev1.Event_builder{Result: vulturev1.Result_builder{
		Content: &content}.Build()}.Build()
}

// put stores items and lets the index catch up.
func (k *karl) put(
	t *testing.T, to stream.Session, items ...stream.Item,
) {
	t.Helper()
	if _, err := k.store.Put(context.Background(), to, items); err != nil {
		t.Fatal(err)
	}
	follow(t, k.recall)
}

// finds checks what a query finds in a span, by the words.
func (k *karl) finds(
	t *testing.T, query string, span stream.Span, want ...string,
) Answer {
	t.Helper()
	a := asked(t, k.recall, query, span, 50)
	if got := texts(a); !slices.Equal(got, want) {
		t.Errorf("%q in %+v: got %q, want %q", query, span, got, want)
	}
	return a
}

// pair is two named sessions, an hour apart.
func pair(t *testing.T) *karl {
	k := real(t)
	k.put(t, session("a", ""), line("a1", 1, turn("otter one")),
		line("a2", 100, turn("otter two")), named("ada"))
	k.put(t, session("b", ""), line("b1", 60, turn("otter three")),
		named("bo"))
	return k
}

// by is a span of one name.
func by(name string) stream.Span {
	return stream.Span{Who: []stream.Who{{Name: name}}}
}

// TestRealByNameAndTime finds words by who said them and when.
//
//	tests: Find
//	behaviour: finds words by who said them and when
//	ft:id=karl.recall.real.real_by_name_and_time
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestRealByNameAndTime(t *testing.T) {
	t.Parallel()
	k := pair(t)
	all := []string{"otter one", "otter three", "otter two"}
	k.finds(t, "otter", stream.Span{}, all...)
	k.finds(t, "otter", by("ada"), "otter one", "otter two")
	k.finds(t, "otter", by("bo"), "otter three")
	k.finds(t, "otter", stream.Span{From: at(50)},
		"otter three", "otter two")
	span := by("ada")
	span.To = at(50)
	k.finds(t, "otter", span, "otter one")
	k.finds(t, "", by("bo"), "otter three")
}

// TestRealAcrossAFork finds what two sessions hold once, in the session
// it began in, and by either of them.
//
//	tests: Find
//	behaviour: gives what a fork shares once, by either session
//	ft:id=karl.recall.real.real_across_a_fork
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestReadOrder
//	added: 2026-12-22
func TestRealAcrossAFork(t *testing.T) {
	t.Parallel()
	k := real(t)
	shared := []stream.Item{line("s1", 1, turn("newt one")),
		line("s2", 60, turn("newt two"))}
	k.put(t, session("a", ""), shared...)
	own := line("f3", 120, turn("newt three"))
	k.put(t, session("fork", ""), append(shared, own)...)
	a := k.finds(t, "newt", stream.Span{},
		"newt one", "newt three", "newt two")
	for _, f := range a.Found {
		// What the fork shares is counted where it began.
		if said(f) != "newt three" && f.Session != "a" {
			t.Errorf("%q is in %q", said(f), f.Session)
		}
	}
	if a.Total != 3 || a.Found[0].Session != "fork" {
		t.Errorf("got %d, newest in %q", a.Total, a.Found[0].Session)
	}
	who := func(key string) stream.Span {
		return stream.Span{Who: []stream.Who{{Session: key}}}
	}
	k.finds(t, "newt", who("a"), "newt one", "newt two")
	k.finds(t, "newt", who("fork"), "newt one", "newt three", "newt two")
}

// TestRealSubagents leaves a subagent out unless it is asked for.
//
//	tests: Find
//	behaviour: leaves a subagent out unless it is asked for
//	ft:id=karl.recall.real.real_subagents
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestRealSubagents(t *testing.T) {
	t.Parallel()
	k := real(t)
	k.put(t, session("a", ""), line("a1", 1, turn("vole lead")))
	k.put(t, session("c", "a"), line("c1", 2, turn("vole helper")))
	k.finds(t, "vole", stream.Span{}, "vole lead")
	k.finds(t, "vole", stream.Span{Subs: true}, "vole helper", "vole lead")
	k.finds(t, "", stream.Span{}, "vole lead")
	lead := stream.Span{Who: []stream.Who{{Session: "a"}}, Subs: true}
	k.finds(t, "vole", lead, "vole helper", "vole lead")
}

// TestRealAfterReplace drops the old words and finds the new.
//
//	tests: Follow, Find
//	behaviour: drops replaced words and finds the new
//	ft:id=karl.recall.real.real_after_replace
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestRemovedUnderFind
//	added: 2026-12-22
func TestRealAfterReplace(t *testing.T) {
	t.Parallel()
	k := real(t)
	k.put(t, session("a", ""), line("a1", 1, turn("mink old")),
		line("a2", 90, turn("mink kept")))
	items := []stream.Item{line("a1", 1, turn("mink new")),
		line("a2", 90, turn("mink kept"))}
	err := k.store.Replace(context.Background(), session("a", ""), items)
	if err != nil {
		t.Fatal(err)
	}
	follow(t, k.recall)
	k.finds(t, "mink", stream.Span{}, "mink kept", "mink new")
	k.finds(t, "old", stream.Span{})
}

// TestRealReopen loads the saved index, reads only what is new, and asks
// only for the kinds searched.
//
//	tests: Open, Follow
//	behaviour: asks only for new events of the kinds searched
//	ft:id=karl.recall.real.real_reopen
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestDamaged
//	added: 2026-12-22
func TestRealReopen(t *testing.T) {
	t.Parallel()
	k := pair(t)
	last := k.recall.current().last
	k.recall = opened(t, k.store, k.path)
	k.finds(t, "otter", by("bo"), "otter three")
	var afters []int64
	var kinds []stream.Kind
	h := hooks{after: func(id int64, asked []stream.Kind) error {
		afters, kinds = append(afters, id), asked
		return nil
	}}
	k.recall = opened(t, h.over(t, k.store), k.path)
	k.put(t, session("b", ""), line("b2", 200, turn("otter four")))
	if afters[0] != last || !slices.Equal(kinds, followed) {
		t.Errorf("asked after %v for %v", afters, kinds)
	}
	k.finds(t, "otter", by("bo"), "otter four", "otter three")
}

// TestFollowUnpacksNoResults spoils every block of results. A follower that
// unpacked one would find it damaged, and say so.
//
//	tests: Follow
//	behaviour: never unpacks a block of results
//	ft:id=karl.recall.real.follow_unpacks_no_results
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestRealDamage
//	added: 2026-12-22
func TestFollowUnpacksNoResults(t *testing.T) {
	t.Parallel()
	k := real(t)
	big := strings.Repeat("seal ", 40_000)
	items := []stream.Item{line("a1", 1, turn("seal asked")),
		line("a2", 60, call("Bash", `{"command":"seal"}`)),
		line("a3", 61, output(big)), line("a4", 62, output(big))}
	if _, err := k.store.Put(context.Background(), session("a", ""),
		items); err != nil {
		t.Fatal(err)
	}
	pgtest.Execute(t, k.url,
		`UPDATE blocks SET size = size + 1 WHERE results`)
	follow(t, k.recall)
	a := k.finds(t, "seal", stream.Span{},
		"seal asked", `{"command":"seal"}`)
	_, err := k.store.After(context.Background(), 0, 9)
	if a.Damaged != 0 || !errors.Is(err, store.ErrDamaged) {
		t.Errorf("damaged %d; reading everything gave %v", a.Damaged, err)
	}
}

// spoiled is two sessions, the block of one of them then damaged.
func spoiled(t *testing.T) *karl {
	k := real(t)
	ctx := context.Background()
	for key, words := range map[string]string{"a": "hare", "b": "stoat"} {
		items := []stream.Item{line(key+"1", 1, turn(words+" one")),
			line(key+"2", 90, turn(words+" two"))}
		_, err := k.store.Put(ctx, session(key, ""), items)
		if err != nil {
			t.Fatal(err)
		}
	}
	pgtest.Execute(t, k.url, `UPDATE blocks SET size = size + 1 WHERE sid =
		(SELECT sid FROM sessions WHERE key = convert_to('a', 'UTF8'))`)
	return k
}

// TestRealDamage follows past a damaged block, says what it could not
// read, keeps saying so once reopened, and takes what is written after.
//
//	tests: Follow, Find
//	behaviour: follows past a damaged block and goes on saying so
//	ft:id=karl.recall.real.real_damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestRealDamage(t *testing.T) {
	t.Parallel()
	k := spoiled(t)
	follow(t, k.recall)
	sound := []string{"stoat one", "stoat two"}
	if a := k.finds(t, "stoat", stream.Span{}, sound...); a.Damaged != 2 {
		t.Errorf("damaged %d", a.Damaged)
	}
	k.finds(t, "hare", stream.Span{})
	k.recall = opened(t, k.store, k.path)
	k.put(t, session("a", ""), line("a3", 200, turn("hare three")))
	if a := k.finds(t, "hare", stream.Span{}, "hare three"); a.Damaged != 2 {
		t.Errorf("once reopened, damaged %d", a.Damaged)
	}
	a := k.finds(t, "", stream.Span{}, "hare three", "stoat one", "stoat two")
	if a.Damaged != 2 || a.Total != 5 {
		t.Errorf("latest: damaged %d of %d", a.Damaged, a.Total)
	}
}

// TestRealFailingDatabase is an error, not damage to be passed over.
//
//	tests: Follow
//	behaviour: returns a failing database as an error, not damage
//	anti-test of: TestRealDamage
//	ft:id=karl.recall.real.real_failing_database
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestRealFailingDatabase(t *testing.T) {
	t.Parallel()
	k := pair(t)
	pgtest.Execute(t, k.url, `DROP TABLE blocks CASCADE`)
	k.recall = opened(t, k.store, filepath.Join(t.TempDir(), "new"))
	err := k.recall.Follow(context.Background())
	if err == nil || errors.Is(err, store.ErrDamaged) {
		t.Fatalf("got %v", err)
	}
}
