// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// found is a finding item of a kind, some days after base, or untimed.
func found(
	key string, position, day int, kind vulturev1.FindingKind,
) stream.Item {
	e := vulturev1.Event_builder{Finding: vulturev1.Finding_builder{
		Kind: &kind}.Build()}.Build()
	i := did(key, position, day, "", "")
	i.Event = e
	return i
}

// The kinds the tests use.
const (
	unreadable = vulturev1.FindingKind_FINDING_KIND_UNREADABLE
	overCap    = vulturev1.FindingKind_FINDING_KIND_OVER_CAP
	torn       = vulturev1.FindingKind_FINDING_KIND_TORN
)

// holed is two named sessions and a subagent, each with something unread.
func holed(t *testing.T) *karl {
	k := real(t)
	k.put(t, session("a", ""), named("ada"),
		found("f1", 1, 1, unreadable), found("f2", 2, 2, overCap),
		found("f3", 3, -1, torn))
	k.put(t, session("b", ""), named("bo"), found("f4", 1, 3, torn))
	k.put(t, session("s", "a"), found("f5", 1, 4, unreadable))
	return k
}

// refOf is what the store calls the event with a key.
func refOf(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

// gapsIn counts what of a span was not read, and names the places by the
// keys of their events.
func gapsIn(t *testing.T, r *Recall, span stream.Span) string {
	t.Helper()
	got, err := r.Unreadable(context.Background(), span)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, ref := range got.Refs {
		for i := range 6 {
			key := fmt.Sprintf("f%d", i)
			if refOf(key) == ref {
				keys = append(keys, key)
			}
		}
	}
	return fmt.Sprintf("%d %v", got.N, keys)
}

// TestUnreadable checks what of a span is counted as not read: by time, by
// party, with and without subagents, the newest named, and after reopening.
//
//	tests: Recall.Unreadable, state.miss, gap.within
//	behaviour: counts the places not read that the span takes in
//	ft:id=karl.recall.gaps.unreadable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestUnreadable(t *testing.T) {
	t.Parallel()
	k := holed(t)
	ada := []stream.Who{{Name: "ada"}}
	day := func(n int) time.Time { return base.Add(time.Duration(n) * 24 * time.Hour) }
	for want, span := range map[string]stream.Span{
		"5 [f5 f4]": {Subs: true},
		"4 [f4 f2]": {},
		"2 [f4 f2]": {From: day(2)},
		"1 [f1]":    {To: day(2), Subs: true},
		"0 []":      {From: day(9)},
		"3 [f2 f1]": {Who: ada},
		"4 [f5 f2]": {Who: ada, Subs: true},
		"1 [f2]":    {Who: ada, From: day(2), To: day(3)},
	} {
		if got := gapsIn(t, k.recall, span); got != want {
			t.Errorf("%+v: %s, want %s", span, got, want)
		}
	}
	k.recall = opened(t, k.store, k.path)
	if got := gapsIn(t, k.recall, stream.Span{Subs: true}); got != "5 [f5 f4]" {
		t.Error("reopened:", got)
	}
}

// TestReadButOdd stores every finding that says a line was read and was
// odd. None counts.
//
//	tests: state.miss
//	behaviour: what was read is not said to be unread
//	anti-test of: TestUnreadable
//	ft:id=karl.recall.gaps.read_but_odd
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestReadButOdd(t *testing.T) {
	t.Parallel()
	m := &made{}
	odd := 0
	for n := range vulturev1.FindingKind_name {
		kind := vulturev1.FindingKind(n)
		if slices.Contains([]vulturev1.FindingKind{
			unreadable, overCap, torn}, kind) {
			continue
		}
		odd++
		m.add("s", "", vulturev1.Event_builder{
			Finding: vulturev1.Finding_builder{Kind: &kind}.Build()}.Build())
	}
	if r := m.index(); odd < 9 || len(r.cur.gaps) != 0 {
		t.Errorf("%d of %d odd kinds counted", len(r.cur.gaps), odd)
	}
}

// TestGapsSaved saves the gaps and reads them back, and refuses what is
// cut short.
//
//	tests: encodeGaps, decodeGaps
//	behaviour: comes back as it was, and not at all if cut
//	ft:id=karl.recall.gaps.saved
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestGapsSaved(t *testing.T) {
	t.Parallel()
	was := []gap{{id: 7, at: untimed, held: 2}, {id: 9, at: 3}}
	whole := encodeGaps(nil, was)
	r := &reader{rest: append(slices.Clone(whole), "after"...)}
	now := decodeGaps(r)
	if r.bad || string(r.rest) != "after" || !reflect.DeepEqual(was, now) {
		t.Errorf("%v, %q follows, got %+v", r.bad, r.rest, now)
	}
	for n := range len(whole) {
		short := &reader{rest: whole[:n]}
		if decodeGaps(short); !short.bad {
			t.Errorf("took the first %d of %d bytes", n, len(whole))
		}
	}
}
