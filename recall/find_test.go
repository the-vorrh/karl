// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
	"pgregory.net/rapid"
)

// fresh is an index of a past in a new directory, caught up.
func fresh(t testing.TB, p *past) *Recall {
	t.Helper()
	r := opened(t, p.store, filepath.Join(t.TempDir(), "index"))
	follow(t, r)
	return r
}

// unindexed are events whose words are not searched, though all say zebra.
func unindexed() []*vulturev1.Event {
	text := "zebra"
	think := vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Kind:     vulturev1.TurnKind_TURN_KIND_PLAIN.Enum(),
		Thinking: []string{"zebra"}}.Build()}.Build()
	return []*vulturev1.Event{think,
		of(vulturev1.TurnKind_TURN_KIND_HARNESS, "zebra harness"),
		of(vulturev1.TurnKind_TURN_KIND_META, "zebra meta"),
		of(vulturev1.TurnKind_TURN_KIND_TOOL_RESULT, "zebra back"),
		of(vulturev1.TurnKind_TURN_KIND_PRESERVED_COPY, "zebra copy"),
		vulturev1.Event_builder{Result: vulturev1.Result_builder{
			Content: &text}.Build()}.Build(),
		vulturev1.Event_builder{Name: vulturev1.Name_builder{
			Text: &text}.Build()}.Build(),
		vulturev1.Event_builder{Record: vulturev1.Record_builder{
			Type: &text}.Build()}.Build(),
	}
}

// indexedTurns are words said in each kind of turn that is searched.
var indexedTurns = map[vulturev1.TurnKind]string{
	vulturev1.TurnKind_TURN_KIND_UNSPECIFIED: "zebra unsaid",
	vulturev1.TurnKind_TURN_KIND_PLAIN:       "zebra plain",
	vulturev1.TurnKind_TURN_KIND_TYPED:       "zebra typed",
	vulturev1.TurnKind_TURN_KIND_TOOL_USE:    "zebra tool use",
	vulturev1.TurnKind_TURN_KIND_SUMMARY:     "zebra summary",
	vulturev1.TurnKind_TURN_KIND_SIDECHAIN:   "zebra sidechain",
}

// TestKinds checks which kinds are searched: every turn a person or the
// model wrote, and nothing else that is not a call.
//
//	tests: Follow, Find, indexed
//	behaviour: searches the turns that were written and nothing else
//	ft:id=karl.recall.find.kinds
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestKinds(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	var want []string
	for kind, text := range indexedTurns {
		p.add(of(kind, text))
		want = append(want, text)
	}
	for _, e := range unindexed() {
		p.add(e)
	}
	slices.Sort(want)
	wants(t, fresh(t, p), "zebra", want...)
}

// TestCalls checks that a call is found by its tool and input values.
//
//	tests: Find, Snippet
//	behaviour: finds a call by tool and input values, not input keys
//	ft:id=karl.recall.find.calls
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestCalls(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	input := `{"command":"grep quokka","limit":17,"in":["pouch"]}`
	p.add(call("Bash", input))
	r := fresh(t, p)
	for _, query := range []string{"quokka", "bash", "17", "pouch"} {
		wants(t, r, query, input)
	}
	wants(t, r, "command")
	if s := find(t, r, "quokka", 1).Found[0].Snippet; s !=
		"grep quokka pouch 17" {
		t.Errorf("snippet %q", s)
	}
}

// TestAnswer checks totals, folding, and when the tally is given.
//
//	tests: Find
//	behaviour: totals and folds matches, and tallies only when cut short
//	ft:id=karl.recall.find.answer
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestRemovedUnderFind
//	added: 2026-12-22
func TestAnswer(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("yak same", "yak same", "yak same", "yak other words here")
	r := fresh(t, p)
	all := find(t, r, "yak", 10)
	if all.Total != 4 || all.Moments != 4 || len(all.Found) != 2 ||
		all.Tally.Platforms != nil ||
		all.Found[0].Repeats+all.Found[1].Repeats != 2 {
		t.Fatalf("got %+v", all)
	}
	one := find(t, r, "yak", 1)
	if len(one.Found) != 1 || one.Total != 4 || one.Tally.Platforms == nil ||
		one.Found[0].Score == 0 || one.Found[0].Matched[0] != "yak" {
		t.Fatalf("got %+v", one)
	}
	none := find(t, r, "absent", 5)
	if none.Total != 0 || none.Found != nil || none.Tally.Platforms != nil {
		t.Fatalf("got %+v", none)
	}
}

// at is so many minutes after base.
func at(minute int) time.Time {
	return base.Add(time.Duration(minute) * time.Minute)
}

// TestMoments checks the gap, sessions, the first holder of a shared event,
// and untimed events.
//
//	tests: Find, moments
//	behaviour: groups matches by session and quiet gap
//	ft:id=karl.recall.find.moments
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAgainstBruteForce
//	added: 2026-12-22
func TestMoments(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.hold(at(0), turn("gnu a"), "one")
	p.hold(at(30), turn("gnu gnu gnu best"), "one", "two")
	p.hold(at(60), turn("gnu c"), "one")
	p.hold(at(91), turn("gnu later"), "one")
	p.hold(at(45), turn("gnu elsewhere"), "two")
	p.hold(time.Time{}, turn("gnu untimed one"), "one")
	p.hold(time.Time{}, turn("gnu untimed two"), "one")
	a := find(t, fresh(t, p), "gnu", 20)
	if a.Total != 7 || a.Moments != 5 || len(a.Found) != 5 {
		t.Fatalf("got %+v", a)
	}
	best := a.Found[0]
	if said(best) != "gnu gnu gnu best" || best.Matches != 3 ||
		best.Session != "one" || !best.First.Equal(base) ||
		!best.Last.Equal(at(60)) {
		t.Fatalf("got %+v", best)
	}
}

// TestRankTies checks that equal moments come in the order stored.
//
//	tests: Find
//	behaviour: ranks equal moments in the order stored
//	ft:id=karl.recall.find.rank_ties
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestNewerFirst
//	added: 2026-12-22
func TestRankTies(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	for _, session := range []string{"c", "a", "b"} {
		p.hold(at(0), turn("ox q"+session), session)
	}
	r := fresh(t, p)
	for range 20 {
		var got []string
		for _, found := range find(t, r, "ox", 9).Found {
			got = append(got, found.Session)
		}
		if !slices.Equal(got, []string{"c", "a", "b"}) {
			t.Fatal(got)
		}
	}
}

// busy is two old turns, and a later session with a turn that is not
// searched.
func busy(t *testing.T) *past {
	p := emptied(t)
	p.put("cod old", "cod middle")
	p.hold(at(600), turn("cod new a"), "two")
	p.hold(at(601), turn("cod new b"), "two")
	meta := of(vulturev1.TurnKind_TURN_KIND_META, "cod meta")
	p.hold(at(602), meta, "two")
	return p
}

// TestEmptyQuery gives the newest moments of the span, and the tally when
// there are more than were given.
//
//	tests: Find
//	behaviour: gives the newest moments of a span for an empty query
//	ft:id=karl.recall.find.empty_query
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestEmptyQuery(t *testing.T) {
	t.Parallel()
	r := fresh(t, busy(t))
	a := find(t, r, "  ", 2)
	want := []string{"cod middle", "cod new b"}
	if !slices.Equal(texts(a), want) || a.Total != 4 ||
		a.Found[0].Matches != 2 || a.Found[0].Session != "two" ||
		a.Found[0].Snippet != "cod new b" || a.Tally.Months == nil {
		t.Fatalf("got %+v", a)
	}
	if all := find(t, r, "", 9); all.Tally.Months != nil ||
		all.Moments != 3 || len(all.Found) != 3 {
		t.Fatalf("got %+v", all)
	}
	if none := find(t, r, "", -1); len(none.Found) != 0 || none.Total != 4 {
		t.Fatalf("got %+v", none)
	}
}

// TestLatestResults folds results that say the same, when they are asked
// for by kind, and keeps those that do not.
//
//	tests: Recall.Find, written
//	behaviour: folds alike results and names in an empty query
//	ft:id=karl.recall.find.latest_results
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestEmptyQueryKinds
//	added: 2026-12-22
func TestLatestResults(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	for _, content := range []string{"ok", "ok", "failed"} {
		p.add(output(content))
	}
	p.add(vulturev1.Event_builder{Name: vulturev1.Name_builder{
		Text: proto.String("named")}.Build()}.Build())
	kinds := []stream.Kind{stream.Result, stream.Name}
	a := asked(t, fresh(t, p), "", stream.Span{Kinds: kinds}, 9)
	if len(a.Found) != 3 || a.Total != 4 {
		t.Fatalf("got %d lines of %d", len(a.Found), a.Total)
	}
}

// TestEmptyQueryKinds keeps to the kinds the span asks for.
//
//	tests: Find
//	behaviour: keeps an empty query to the kinds asked for
//	ft:id=karl.recall.find.empty_query_kinds
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestEmptyQuery
//	added: 2026-12-22
func TestEmptyQueryKinds(t *testing.T) {
	t.Parallel()
	r := fresh(t, busy(t))
	meta := stream.Turn(vulturev1.TurnKind_TURN_KIND_META)
	a := asked(t, r, "", stream.Span{Kinds: []stream.Kind{meta}}, 5)
	if !slices.Equal(texts(a), []string{"cod meta"}) || a.Total != 1 {
		t.Fatalf("got %+v", a)
	}
}

// TestRemovedUnderFind checks events that go between the search and the
// reading: the next of the moment or a repeat stands in, and a lone one is
// dropped.
//
//	tests: Find
//	behaviour: drops or replaces events removed during a search
//	anti-test of: TestEmptyQuery
//	ft:id=karl.recall.find.removed_under_find
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestRemovedUnderFind(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("emu twice", "emu twice", "emu once", "emu kept")
	p.hold(at(9000), turn("emu emu pair"), "two")
	p.hold(at(9001), turn("emu other of the pair"), "two")
	path := filepath.Join(t.TempDir(), "index")
	// The one read first of each goes: the newer copy, the better of two.
	going := func() {}
	h := hooks{get: func() { going() }}
	r := opened(t, h.over(t, p.store), path)
	follow(t, r)
	going = func() {
		going = func() {}
		p.drop("e2", "e3", "e5")
	}
	a := find(t, r, "emu", 10)
	want := []string{"emu kept", "emu other of the pair", "emu twice"}
	if !slices.Equal(texts(a), want) || a.Total != 3 || a.Moments != 3 ||
		a.Damaged != 0 || a.Tally.Platforms != nil {
		t.Fatalf("got %+v", a)
	}
}

// vocabulary is what made up documents are written from.
var vocabulary = []string{"ant", "bee", "cat", "dog", "eel"}

// parties are the sessions of made up documents.
var parties = []string{"a", "b", "c"}

// remade replaces what the parties hold with events drawn afresh, over a
// few hours.
func remade(rt *rapid.T, p *past) {
	document := rapid.SliceOfN(rapid.SampledFrom(vocabulary), 1, 4)
	items := map[string][]stream.Item{}
	for range rapid.IntRange(0, 30).Draw(rt, "n") {
		minute := rapid.IntRange(0, 500).Draw(rt, "minute")
		text := strings.Join(document.Draw(rt, "words"), " ")
		key := rapid.SampledFrom(parties).Draw(rt, "session")
		items[key] = append(items[key], p.item(at(minute), turn(text)))
	}
	for _, key := range parties {
		p.replace(key, items[key])
	}
}

// brute finds by looking at every document: how many events match, and in
// how many moments.
func brute(p *past, word string, span stream.Span) (events, moments int) {
	times := map[string][]time.Time{}
	for _, key := range parties {
		for _, item := range p.held[key] {
			texts := item.Event.GetTurn().GetTexts()[0]
			if slices.Contains(strings.Fields(texts), word) &&
				!item.Time.Before(span.From) {
				times[key] = append(times[key], item.Time)
				events++
			}
		}
	}
	for _, all := range times {
		slices.SortFunc(all, time.Time.Compare)
		for i, t := range all {
			if i == 0 || t.Sub(all[i-1]) > MomentGap {
				moments++
			}
		}
	}
	return events, moments
}

// TestAgainstBruteForce compares Find with looking at everything.
//
//	tests: Find
//	behaviour: counts events and moments as looking at everything does
//	ft:id=karl.recall.find.against_brute_force
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestRemovedUnderFind
//	added: 2026-12-22
func TestAgainstBruteForce(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	path := filepath.Join(t.TempDir(), "index")
	rapid.Check(t, func(rt *rapid.T) {
		// Each run replaces what was there, so the file is built again
		// whenever something went.
		remade(rt, p)
		r := opened(t, p.store, path)
		r.now = still
		follow(t, r)
		word := rapid.SampledFrom(vocabulary).Draw(rt, "word")
		from := rapid.IntRange(0, 500).Draw(rt, "from")
		span := stream.Span{From: at(from)}
		limit := rapid.IntRange(0, 8).Draw(rt, "limit")
		a, err := r.Find(context.Background(), word, span, limit)
		if err != nil {
			rt.Fatal(err)
		}
		events, moments := brute(p, word, span)
		compare(rt, a, events, moments, limit)
	})
}

// compare checks an answer against the true counts.
func compare(rt *rapid.T, a Answer, events, moments, limit int) {
	got := texts(a)
	matches := 0
	for _, f := range a.Found {
		matches += f.Matches
	}
	short := len(a.Found) < limit
	if a.Total != events || a.Moments != moments || matches > events ||
		len(a.Found) > limit || len(slices.Compact(got)) != len(a.Found) ||
		short && given(a.Found) != moments {
		rt.Fatalf("got %+v, want %d in %d", a, events, moments)
	}
	if (a.Tally.Platforms != nil) != (moments > given(a.Found)) {
		rt.Fatalf("tally %+v", a.Tally)
	}
}
