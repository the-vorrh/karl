// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// TestNothingNewIsNotWrittenAgain follows twice with a clock that makes
// every change due to be saved, and weighs what is on the disk.
//
//	tests: Recall.settle, Recall.commit, Recall.measured
//	behaviour: a follow with nothing new writes no manifest, and Bytes is
//	the size of what the index has on the disk
//	anti-test of: TestSavedWhenDue
//	ft:id=karl.recall.idle.unwritten
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestNothingNewIsNotWrittenAgain(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("eft")
	r := fresh(t, p)
	was := r.seq
	follow(t, r)
	if r.seq != was {
		t.Error("manifest", was, "was written again, as", r.seq)
	}
	size := int64(0)
	for _, file := range append(segmentsAt(t, r.path),
		filepath.Join(r.path, manifestName)) {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		size += info.Size()
	}
	if r.Bytes() != size {
		t.Error(r.Bytes(), "bytes said,", size, "there")
	}
}

// TestEveryIDIsReadBack lists ids that each take a byte, and some that take
// more.
//
//	tests: listed, idList.all
//	behaviour: a list gives back every id, the last too
//	anti-test of: TestIdsAsAddedWhole
//	ft:id=karl.recall.ids.read_back
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestEveryIDIsReadBack(t *testing.T) {
	t.Parallel()
	for _, ids := range [][]int64{{1}, {1, 2, 3}, {5, 900, 901}} {
		l := listed(ids)
		if got := l.all(); !slices.Equal(got, ids) {
			t.Error("listed", ids, "read", got)
		}
	}
}

// TestAnUnsureMentionIsCountedOnlyWhenAsked names a file from a directory
// nothing says, once acting on it and once only naming it.
//
//	tests: question.unsure
//	behaviour: what only names a path is counted only when mentions are
//	asked for, sure or not
//	anti-test of: TestNaming
//	ft:id=karl.recall.naming.unsure_mention
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAnUnsureMentionIsCountedOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.add(call("Read", `{"file_path":"go.mod"}`))
	p.add(call("Grep", `{"pattern":"go.mod","path":"src"}`))
	r := fresh(t, p)
	for mentions, want := range map[bool]int{false: 1, true: 2} {
		n, err := r.Naming(context.Background(),
			Asked{Path: "/w/go.mod", Mentions: mentions}, stream.Span{}, 3)
		if err != nil || len(n.Unsure) != 1 || n.Unsure[0].N != want {
			t.Error(mentions, "counted", n.Unsure, err)
		}
	}
}

// TestARepairCutShortForgetsNothing loses a segment and stops reading it
// again part way, after some of it has been written, as a process that dies
// there would.
//
//	tests: Recall.repair, Recall.commit
//	behaviour: what was not yet read again is read by whoever comes next
//	anti-test of: TestARepairThatFailsIsTriedAgain
//	ft:id=karl.recall.repair.cut_short
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestARepairCutShortForgetsNothing(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("eft one", "eft two", "eft three")
	at := indexPath(t)
	follow(t, opened(t, p.store, at))
	spoil(t, at, "cut")
	reads := 0
	r := opened(t, hooks{after: func(int64, []stream.Kind) error {
		if reads++; reads == 3 {
			return errDown
		}
		return nil
	}}.over(t, p.store), at)
	r.reads, r.flushBytes = 1, 1
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
	next := opened(t, p.store, at)
	follow(t, next)
	wants(t, next, "eft", "eft one", "eft three", "eft two")
}

// TestAFaultCostsOnlyWhatWasInTheSegment damages the later of two segments
// after it was opened, has a search meet it, and watches where the follow
// that mends it reads from.
//
//	tests: Recall.recheck
//	behaviour: what is sound is kept, and not read from the store again
//	anti-test of: TestAFaultMetLateIsMadeGood
//	ft:id=karl.recall.recheck.kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAFaultCostsOnlyWhatWasInTheSegment(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("eft one", "eft two")
	at := indexPath(t)
	follow(t, opened(t, p.store, at))
	p.put("newt")
	follow(t, opened(t, p.store, at))
	var from []int64
	r := opened(t, hooks{after: func(id int64, _ []stream.Kind) error {
		from = append(from, id)
		return nil
	}}.over(t, p.store), at)
	if len(r.current().pieces) != 2 {
		t.Fatal("not two segments")
	}
	later := r.current().pieces[1].segment().Path()
	if err := os.Truncate(later, 0); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, err := r.Find(ctx, "newt", stream.Span{}, 3)
	if !errors.Is(err, segment.ErrDamaged) {
		t.Fatal(err)
	}
	follow(t, r)
	wants(t, r, "newt", "newt")
	if len(from) == 0 || slices.Min(from) == 0 {
		t.Error("read from", from)
	}
}

// TestALineReadAloneThatFailsIsSaid has the store find two calls damaged
// when read together, and then fail when one is read alone.
//
//	tests: question.calls, question.oneByOne
//	behaviour: a failure reading a call alone is returned, not a short list
//	anti-test of: TestNamingDamaged
//	ft:id=karl.recall.naming.alone
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestALineReadAloneThatFailsIsSaid(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.add(call("Read", `{"file_path":"/w/a.go"}`))
	p.add(call("Edit", `{"file_path":"/w/a.go"}`))
	r := fresh(t, p)
	r.store = &faulty{Store: p.store, get: func(ids []int64) error {
		if len(ids) > 1 {
			return store.ErrDamaged
		}
		return errDown
	}}
	_, err := r.Naming(context.Background(), Asked{Path: "/w/a.go"},
		stream.Span{}, 3)
	if !errors.Is(err, errDown) {
		t.Error(err)
	}
}

// TestAManifestNoNewerIsNotTakenUp touches the manifest, so that it is
// looked at again and found to be the one already held.
//
//	tests: Recall.adopt
//	behaviour: what is held is kept when the disk has nothing newer
//	anti-test of: TestAnotherWritersWorkIsTakenUp
//	ft:id=karl.recall.adopt.no_newer
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAManifestNoNewerIsNotTakenUp(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("eft")
	r := fresh(t, p)
	held := r.current()
	later := time.Now().Add(time.Hour)
	err := os.Chtimes(filepath.Join(r.path, manifestName), later, later)
	if err != nil {
		t.Fatal(err)
	}
	follow(t, r)
	if r.current() != held {
		t.Error("loaded again what it held")
	}
}
