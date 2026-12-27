// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"pgregory.net/rapid"
)

// history is a generated one, and what is changed in it afterwards.
type history struct {
	*karl
	// sessions are every session there is, and items what each was given.
	sessions []stream.Session
	items    map[string][]stream.Item
	n        int
}

// still is a clock that does not move, so that an index saves only what
// must be, and a test that follows often does not wait on the disk.
func still() time.Time { return base }

// generated collects a made history, and follows it.
func generated(t *testing.T) *history {
	t.Helper()
	h := &history{karl: real(t), items: map[string][]stream.Item{}}
	h.recall.now = still
	plan := generate.Plan{Seed: 5, Sessions: 14, Events: 336}
	for source, err := range generate.New(plan).Sources() {
		if err != nil {
			t.Fatal(err)
		}
		h.sessions = append(h.sessions, source.Session)
		for item, err := range source.Items {
			if err != nil {
				t.Fatal(err)
			}
			key := source.Session.Key
			h.items[key] = append(h.items[key], item)
		}
	}
	made := generate.New(plan).Sources()
	got, err := collect.Run(context.Background(), h.store, made)
	if err != nil || got.Failed != 0 {
		t.Fatal(got, err)
	}
	follow(t, h.recall)
	return h
}

// fatal is what a test and a property both offer.
type fatal interface {
	// Fatal records a failure and stops.
	Fatal(...any)
	// Fatalf does so with a format.
	Fatalf(string, ...any)
}

// put gives a session some items.
func (h *history) put(t fatal, to stream.Session, items ...stream.Item) {
	_, err := h.store.Put(context.Background(), to, items)
	if err != nil {
		t.Fatal(err)
	}
	h.items[to.Key] = append(h.items[to.Key], items...)
}

// fresh is an item no session has, timed among the history or not at all.
func (h *history) fresh(
	t *rapid.T, position int, e *vulturev1.Event,
) stream.Item {
	h.n++
	var at time.Time
	if rapid.IntRange(0, 4).Draw(t, "timed") > 0 {
		hours := rapid.IntRange(0, 24*200).Draw(t, "hour")
		at = time.Date(2031, 3, 1, hours, 0, 0, 1000, time.UTC)
	}
	return stream.Item{Key: fmt.Sprintf("changed-%d", h.n),
		Position: int64(position), Time: at, Event: e}
}

// The names that sessions are given and asked for by.
var givenNames = []string{"Ada", "Bo", "Cy", "Pipkin", "Thimbleby"}

// naming is an item that names a session.
func (h *history) naming(t *rapid.T) stream.Item {
	name := rapid.SampledFrom(givenNames).Draw(t, "name")
	kind := vulturev1.NameKind_NAME_KIND_AGENT
	h.n++
	return h.fresh(t, 100_000+h.n, vulturev1.Event_builder{
		Name: vulturev1.Name_builder{Kind: &kind, Text: &name}.Build()}.
		Build())
}

// some draws a session.
func (h *history) some(t *rapid.T, label string) stream.Session {
	return rapid.SampledFrom(h.sessions).Draw(t, label)
}

// borrowed draws some of the items a session was given.
func (h *history) borrowed(t *rapid.T) []stream.Item {
	from := h.items[h.some(t, "from").Key]
	if len(from) == 0 {
		return nil
	}
	first := rapid.IntRange(0, len(from)-1).Draw(t, "first")
	return from[first:min(first+rapid.IntRange(1, 6).Draw(t, "n"),
		len(from))]
}

// The changes a history takes after it was first followed.
var changes = []func(h *history, t *rapid.T){
	// An event of its own, a turn or a call or something not read.
	func(h *history, t *rapid.T) {
		e := rapid.SampledFrom([]*vulturev1.Event{turn("ant bee"),
			call("Read", `{"path":"a.go"}`), gapped()}).Draw(t, "what")
		to := h.some(t, "to")
		h.put(t, to, h.fresh(t, 200_000+h.n, e))
	},
	// A new name.
	func(h *history, t *rapid.T) {
		h.put(t, h.some(t, "to"), h.naming(t))
	},
	// A fork that holds only what is stored.
	func(h *history, t *rapid.T) {
		h.n++
		fork := session(fmt.Sprintf("fork-%d", h.n), "")
		h.sessions = append(h.sessions, fork)
		h.put(t, fork, h.borrowed(t)...)
	},
	// Stored events come to a session that was there.
	func(h *history, t *rapid.T) {
		h.put(t, h.some(t, "to"), h.borrowed(t)...)
	},
	// A parent learned late, which may be a subagent itself.
	func(h *history, t *rapid.T) {
		child, parent := h.some(t, "child"), h.some(t, "parent")
		about := &vulturev1.Session{}
		about.SetId(child.About.GetId())
		about.SetParentSession(parent.About.GetId())
		child.About, child.Platform = about, parent.Platform
		h.put(t, child)
	},
	// A session is left holding less, whether or not others hold it.
	func(h *history, t *rapid.T) {
		of := h.some(t, "of")
		items := h.items[of.Key]
		if len(items) == 0 {
			return
		}
		at := rapid.IntRange(0, len(items)-1).Draw(t, "drop")
		items = slices.Delete(slices.Clone(items), at, at+1)
		err := h.store.Replace(context.Background(), of, items)
		// What it was given may since have been said otherwise where it
		// is shared, which the store refuses.
		if errors.Is(err, store.ErrShared) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		h.items[of.Key] = items
	},
}

// gapped is something that could not be read.
func gapped() *vulturev1.Event {
	kind := vulturev1.FindingKind_FINDING_KIND_UNREADABLE
	return vulturev1.Event_builder{Finding: vulturev1.Finding_builder{
		Kind: &kind}.Build()}.Build()
}

// drawSpan draws a span of any sort over the history.
func (h *history) drawSpan(t *rapid.T) stream.Span {
	span := stream.Span{Subs: rapid.Bool().Draw(t, "subs")}
	for range rapid.IntRange(0, 3).Draw(t, "who") {
		who := stream.Who{Name: rapid.SampledFrom(append(
			[]string{"", "nobody"}, givenNames...)).Draw(t, "by")}
		if rapid.Bool().Draw(t, "key") {
			who = stream.Who{Session: h.some(t, "one").Key}
		}
		span.Who = append(span.Who, who)
	}
	moment := func(label string) time.Time {
		if rapid.Bool().Draw(t, label+"?") {
			return time.Time{}
		}
		hours := rapid.IntRange(0, 24*200).Draw(t, label)
		ns := rapid.SampledFrom([]int{0, 500, 1000, 1500}).Draw(t, "ns")
		return time.Date(2031, 3, 1, hours, 0, 0, ns, time.UTC)
	}
	span.From, span.To = moment("from"), moment("to")
	if rapid.IntRange(0, 3).Draw(t, "kinds?") == 0 {
		span.Kinds = rapid.SliceOfN(rapid.SampledFrom(followed), 1, 3).
			Draw(t, "kinds")
	}
	if rapid.IntRange(0, 3).Draw(t, "roles?") == 0 {
		span.Roles = []vulturev1.Role{rapid.SampledFrom(
			[]vulturev1.Role{0, 1, 2}).Draw(t, "role")}
	}
	return span
}

// known are the ids the index has something of, in no order.
func (h *history) known() []int64 {
	st := h.recall.current()
	ids := slices.Collect(maps.Keys(st.docs))
	for _, p := range st.pieces {
		p.each(func(id int64, _ note) { ids = append(ids, id) })
	}
	for _, g := range st.gaps {
		ids = append(ids, g.id)
	}
	return ids
}

// narrowed is st.narrow of documents whose notes are looked up.
func narrowed(
	st *state, ids []int64, span stream.Span,
) ([]int64, store.Tally) {
	notes := make([]note, len(ids))
	for i, id := range ids {
		notes[i], _ = st.lookup(id)
	}
	return st.narrow(ids, notes, span)
}

// answers is what recall and the store's Among each make of a span.
func (h *history) answers(
	t fatal, ids []int64, span stream.Span,
) (got, want string) {
	st := h.recall.current()
	// Gaps are no documents, and are counted by themselves.
	docs := slices.DeleteFunc(slices.Clone(ids), func(id int64) bool {
		_, doc := st.lookup(id)
		return !doc
	})
	kept, tally := narrowed(st, docs, span)
	var holes []int64
	for _, g := range st.gaps {
		holes = append(holes, g.id)
	}
	gapped, _, err := h.store.Among(context.Background(), holes, span)
	wanted, total, err2 := h.store.Among(context.Background(), docs, span)
	unread, err3 := h.recall.Unreadable(context.Background(), span)
	if err != nil || err2 != nil || err3 != nil {
		t.Fatalf("%v %v %v", err, err2, err3)
	}
	say := func(kept []int64, tally store.Tally, gaps int) string {
		return fmt.Sprintf("%v %v and %d not read", kept, tally, gaps)
	}
	if !reflect.DeepEqual(tally, total) {
		return say(kept, tally, unread.N), say(wanted, total, 0)
	}
	return say(kept, tally, unread.N), say(wanted, total, len(gapped))
}

// TestNarrowsAsAmongDoes changes a generated history in every way that
// bears on a span, follows, and draws spans. recall keeps and tallies just
// what the store's Among does.
//
//	tests: state.narrow, Recall.Unreadable, roster.follow, sieve.takes
//	behaviour: after a follow, equal to Among for any span
//	ft:id=karl.recall.narrow.as_among
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestNarrowsAsOfTheLastFollow
//	added: 2026-12-23
func TestNarrowsAsAmongDoes(t *testing.T) {
	t.Parallel()
	h := generated(t)
	rapid.Check(t, func(rt *rapid.T) {
		rapid.SampledFrom(changes).Draw(rt, "change")(h, rt)
		follow(t, h.recall)
		ids := h.known()
		slices.Sort(ids)
		for range 3 {
			span := h.drawSpan(rt)
			if got, want := h.answers(rt, ids, span); got != want {
				rt.Fatalf("%+v:\n got %s\nwant %s", span, got, want)
			}
		}
	})
}

// renamed is a later name of a session, an event of its own.
func renamed(n int, name string) stream.Item {
	i := named(name)
	i.Key, i.Position = fmt.Sprintf("rename %d", n), int64(2000+n)
	return i
}

// TestNarrowsAsOfTheLastFollow renames, forks and re-parents after a
// follow. The answer stays what it was until the next follow, which puts
// it right.
//
//	tests: Recall.Follow, Recall.sync, state.narrow
//	behaviour: as of the last follow, and right again after the next
//	anti-test of: TestNarrowsAsAmongDoes
//	ft:id=karl.recall.narrow.as_of_follow
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestNarrowsAsOfTheLastFollow(t *testing.T) {
	t.Parallel()
	k := real(t)
	ctx := context.Background()
	ada := stream.Span{Who: []stream.Who{{Name: "ada"}}}
	k.put(t, session("a", ""), line("a1", 1, turn("otter one")),
		named("ada"))
	k.put(t, session("b", ""), line("b1", 2, turn("otter two")))
	want := func(when string, span stream.Span, words ...string) {
		t.Helper()
		if got := texts(find(t, k.recall, "otter", 9)); len(got) == 0 {
			t.Fatal("nothing at all")
		}
		if got := texts(asked(t, k.recall, "otter", span, 9)); !slices.
			Equal(got, words) {
			t.Errorf("%s: %q, want %q", when, got, words)
		}
	}
	want("followed", ada, "otter one")
	later := []struct {
		to    stream.Session
		items []stream.Item
	}{
		{session("b", ""), []stream.Item{renamed(1, "bo")}},
		{session("a", ""), []stream.Item{renamed(2, "cy")}},
		{session("b", ""), []stream.Item{renamed(3, "ada")}},
		{session("f", ""), []stream.Item{
			line("a1", 1, turn("otter one"))}},
		{session("f", ""), []stream.Item{renamed(4, "ada")}},
		{session("b", "a"), nil},
	}
	for _, c := range later[:4] {
		if _, err := k.store.Put(ctx, c.to, c.items); err != nil {
			t.Fatal(err)
		}
	}
	want("changed, not followed", ada, "otter one")
	follow(t, k.recall)
	want("renamed", ada, "otter two")
	for _, c := range later[4:] {
		if _, err := k.store.Put(ctx, c.to, c.items); err != nil {
			t.Fatal(err)
		}
	}
	want("changed again, not followed", ada, "otter two")
	follow(t, k.recall)
	// The fork is ada's now, and b a subagent, left out unless asked.
	want("forked and re-parented", ada, "otter one")
	ada.Subs = true
	want("with subagents", ada, "otter one", "otter two")
	want("everyone", stream.Span{}, "otter one")
}
