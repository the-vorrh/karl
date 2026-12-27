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
	"google.golang.org/protobuf/encoding/protowire"
)

// nameOf reads what the only holder of an event is called and titled.
func nameOf(t *testing.T, s *Store) [2]string {
	t.Helper()
	held := all(t, s)[0].Held[0]
	return [2]string{held.Name, held.Title}
}

// Kinds of title.
const (
	custom    = vulturev1.NameKind_NAME_KIND_CUSTOM_TITLE
	generated = vulturev1.NameKind_NAME_KIND_AI_TITLE
)

// TestTheNamesThatHold gives names and titles and reads which hold: the
// last by position, and a custom title before a generated one.
//
//	tests: Store.Put
//	behaviour: holds the last name, a custom title before a generated
//	ft:id=karl.store.model.the_names_that_hold
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestTheNamesThatHold(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	session := sess("a")
	session.About.SetTitle("from about")
	put(t, s, 1, session, item("x", 1))
	steps := []struct {
		give stream.Item
		want [2]string
	}{
		{naming("g1", 20, generated, "made"), [2]string{"", "made"}},
		{named("n5", 5, "ada"), [2]string{"ada", "made"}},
		{named("n3", 3, "bo"), [2]string{"ada", "made"}},
		{naming("c1", 2, custom, "mine"), [2]string{"ada", "mine"}},
		{naming("g2", 30, generated, "newer"), [2]string{"ada", "mine"}},
		{named("n9", 9, "cy"), [2]string{"cy", "mine"}},
		{naming("c2", 1, custom, "old"), [2]string{"cy", "mine"}},
		{naming("c3", 4, custom, ""), [2]string{"cy", ""}},
		{named("n10", 10, ""), [2]string{"", ""}},
	}
	if got := nameOf(t, s); got != [2]string{"", "from about"} {
		t.Fatalf("with no names given they are %q", got)
	}
	for i, step := range steps {
		put(t, s, 1, session, step.give)
		put(t, s, 0, session, step.give)
		if got := nameOf(t, s); got != step.want {
			t.Fatalf("after step %d names are %q", i, got)
		}
	}
}

// TestNamesAreEventsToo gives a name back as the event it was.
//
//	tests: Store.Span
//	behaviour: gives a name back as the event it was
//	ft:id=karl.store.model.names_are_events_too
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestNamesAreEventsToo(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 1, sess("a"), named("n", 1, "ada"))
	got := spanned(t, s, stream.Span{Kinds: []stream.Kind{stream.Name}})
	if len(got) != 1 || got[0].Event.GetName().GetText() != "ada" ||
		!got[0].Time.IsZero() {
		t.Fatalf("got %+v", got)
	}
	typed := stream.Turn(vulturev1.TurnKind_TURN_KIND_TYPED)
	keys(t, spanned(t, s, stream.Span{Kinds: []stream.Kind{typed}}))
}

// held is which sessions hold the event of each key.
func held(t *testing.T, s *Store) map[string][]string {
	t.Helper()
	holders := map[string][]string{}
	for _, e := range all(t, s) {
		for _, h := range e.Held {
			key := keyOf(e)
			holders[key] = append(holders[key], h.Session.Key)
		}
	}
	return holders
}

// TestReplaceRemoves drops what no session holds, keeps what another does,
// and changes the generation only when something went.
//
//	tests: Store.Replace
//	behaviour: removes only what no session holds any longer
//	ft:id=karl.store.model.replace_removes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestReplaceRemoves(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	start := generation(t, s)
	put(t, s, 3, sess("a"), lines("x", 3)...)
	put(t, s, 0, sess("b"), item("x:1", 1))
	before := all(t, s)
	replace(t, s, sess("a"), lines("x", 3)...)
	if generation(t, s) != start || all(t, s)[2].ID != before[2].ID {
		t.Error("replacing with the same items removed something")
	}
	replace(t, s, sess("a"), item("x:2", 1), item("y", 2))
	keys(t, all(t, s), "x:1", "x:2", "y")
	if _, err := s.Get(t.Context(), []int64{before[2].ID}); !errors.Is(err,
		ErrNotFound) || generation(t, s) != start+1 {
		t.Errorf("generation %d, get gave %v", generation(t, s), err)
	}
	if got := held(t, s)["x:1"]; !slices.Equal(got, []string{"b"}) {
		t.Errorf("x:1 is held by %q", got)
	}
	replace(t, s, sess("a"))
	keys(t, all(t, s), "x:1")
}

// TestReplaceKeepsWhatOnlyMoved takes new lines and positions without
// storing an event again.
//
//	tests: Store.Replace
//	behaviour: moves an event without storing it again
//	anti-test of: TestReplaceRemoves
//	ft:id=karl.store.model.replace_keeps_what_only_moved
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestReplaceKeepsWhatOnlyMoved(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	start := generation(t, s)
	put(t, s, 2, sess("a"), lines("x", 2)...)
	before := all(t, s)
	moved := lines("x", 2)
	moved[0].Position, moved[1].Position = 8, 9
	moved[0].Event = said("words of x:1", vulturev1.Role_ROLE_USER, 41)
	replace(t, s, sess("a"), moved...)
	after := all(t, s)
	if after[0].ID != before[0].ID || generation(t, s) != start ||
		after[0].Event.GetTurn().GetCite().GetLine() != 41 ||
		after[1].Held[0].Position != 9 {
		t.Errorf("got %+v", after[0])
	}
}

// reordered is an event carrying two unknown fields, in either order. The
// two are equal to protobuf, though their bytes differ.
func reordered(first, second protowire.Number) *vulturev1.Event {
	e := said("words", vulturev1.Role_ROLE_USER, 1)
	var extra []byte
	for _, n := range []protowire.Number{first, second} {
		extra = protowire.AppendTag(extra, n, protowire.VarintType)
		extra = protowire.AppendVarint(extra, uint64(n))
	}
	e.GetTurn().ProtoReflect().SetUnknown(extra)
	return e
}

// TestReplaceComparesMessages does not take other bytes for another event.
//
//	tests: Store.Replace
//	behaviour: treats the same message in other bytes as unchanged
//	ft:id=karl.store.model.replace_compares_messages
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestReplaceComparesMessages(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	start := generation(t, s)
	replace(t, s, sess("a"), eventAt("x", 1, reordered(900, 901)))
	id := all(t, s)[0].ID
	replace(t, s, sess("a"), eventAt("x", 1, reordered(901, 900)))
	if all(t, s)[0].ID != id || generation(t, s) != start {
		t.Error("the same event in other bytes was stored again")
	}
}

// changes are ways an item can differ that make it another event.
func changes() map[string]stream.Item {
	text, when, medium := item("x:1", 1), item("x:1", 1), item("x:1", 1)
	text.Event = said("said again", vulturev1.Role_ROLE_USER, 1)
	when.Time = time.Time{}
	medium.Medium = "irc"
	return map[string]stream.Item{"text": text, "time": when,
		"medium": medium}
}

// TestReplaceStoresChanges gives a changed event a new, higher id.
//
//	tests: Store.Replace
//	behaviour: gives a changed event a new, higher id
//	ft:id=karl.store.model.replace_stores_changes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestReplaceStoresChanges(t *testing.T) {
	t.Parallel()
	for what, edited := range changes() {
		s := open(t, pgtest.Fresh(t))
		start := generation(t, s)
		replace(t, s, sess("a"), lines("x", 3)...)
		before := all(t, s)
		replace(t, s, sess("a"), edited, item("x:2", 2), item("x:3", 3))
		after := all(t, s)
		keys(t, after, "x:2", "x:3", "x:1")
		if after[2].ID <= before[2].ID || generation(t, s) != start+1 ||
			after[2].Time != edited.Time || after[2].Medium != edited.Medium {
			t.Errorf("after a change of %s: %+v", what, after[2])
		}
	}
}

// TestReplaceNames leaves a session only the names given.
//
//	tests: Store.Replace
//	behaviour: leaves a session only the names given
//	ft:id=karl.store.model.replace_names
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestReplaceNames(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 3, sess("a"), item("x", 1),
		named("n9", 9, "ada"), naming("c", 8, custom, "plan"))
	replace(t, s, sess("a"), item("x", 1), named("n2", 2, "bo"))
	if got := nameOf(t, s); got != [2]string{"bo"} {
		t.Errorf("names are %q", got)
	}
	keys(t, spanned(t, s, stream.Span{Who: called("ada")}))
}

// TestReplaceWillNotChangeShared fails whole when another session holds a
// changed event.
//
//	tests: Store.Replace
//	behaviour: fails whole rather than change a shared event
//	anti-test of: TestReplaceStoresChanges
//	ft:id=karl.store.model.replace_will_not_change_shared
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestReplaceWillNotChangeShared(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	start := generation(t, s)
	put(t, s, 2, sess("a"), lines("x", 2)...)
	put(t, s, 0, sess("b"), item("x:2", 2))
	before := held(t, s)
	edited := item("x:2", 2)
	edited.Event = said("rewritten", vulturev1.Role_ROLE_USER, 2)
	err := s.Replace(t.Context(), sess("a"),
		[]stream.Item{edited, item("y", 3)})
	if !errors.Is(err, ErrShared) {
		t.Fatalf("got %v", err)
	}
	keys(t, all(t, s), "x:1", "x:2")
	if after := held(t, s); len(after["x:1"]) != 1 ||
		len(after["x:2"]) != len(before["x:2"]) || generation(t, s) != start {
		t.Errorf("a failed replace left %v", after)
	}
}

// TestReplaceLargeBatch changes every event across several chunks.
//
//	tests: Store.Replace
//	behaviour: replaces every event across several chunks
//	ft:id=karl.store.model.replace_large_batch
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestReplaceLargeBatch(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	start := generation(t, s)
	s.chunk = 4
	batch := lines("x", 2*s.chunk+3)
	replace(t, s, sess("a"), batch...)
	for i := range batch {
		batch[i].Event = said("changed", vulturev1.Role_ROLE_USER, i+1)
	}
	replace(t, s, sess("a"), batch...)
	got := all(t, s)
	if len(got) != len(batch) || generation(t, s) != start+1 {
		t.Fatalf("%d events, generation %d", len(got), generation(t, s))
	}
	for _, e := range got {
		if e.Event.GetTurn().GetTexts()[0] != "changed" {
			t.Fatalf("%s kept its old text", keyOf(e))
		}
	}
}
