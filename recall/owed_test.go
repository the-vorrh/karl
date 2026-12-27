// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/measure"
)

// TestAMergeOwedIsMadeAfterMemory removes much of a segment while something
// new is in memory, so that memory has to be written before the segment can
// be written anew.
//
//	tests: Recall.merges
//	behaviour: a follow leaves no merge owed, though memory goes first
//	anti-test of: TestSegmentsAsOne
//	ft:id=karl.recall.maintain.owed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAMergeOwedIsMadeAfterMemory(t *testing.T) {
	t.Parallel()
	p := worded(t, 30)
	r := tiny(opened(t, p.store, indexPath(t)))
	follow(t, r)
	// Nothing is due to be saved, so what is new stays in memory until the
	// merge wants it written.
	r.now, r.savedAt, r.few = still, still(), 1<<30
	var gone []string
	for _, item := range p.held["one"][:12] {
		gone = append(gone, item.Key)
	}
	p.drop(gone...)
	p.put("teal new")
	follow(t, r)
	if _, _, owed := r.pick(r.current()); owed {
		t.Error("a merge is still owed")
	}
}

// TestEachMergeIsCountedOnce asks for merges of a disk with no room, of a
// machine short of memory at the start and part way, and then of neither.
//
//	tests: Recall.merges, Recall.merge
//	behaviour: one merge refused, deferred or made is counted as one
//	anti-test of: TestFollowWhileShort
//	ft:id=karl.recall.maintain.counted
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestEachMergeIsCountedOnce(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put(strings.Fields(strings.Repeat("teal ", 600))...)
	r := tiny(opened(t, p.store, indexPath(t)))
	r.reads, r.flushBytes = 150, 1
	free := uint64(0)
	Disk(func() (uint64, error) { return free, nil }, 1000)(r)
	follow(t, r)
	// Nothing is new, so each follow from here makes its merges once.
	told := func(short func() int) (map[string]int64, int64) {
		t.Helper()
		got := map[string]measure.Story{}
		r.short, r.patience = short, time.Millisecond
		if err := r.Follow(kept(got)); err != nil {
			t.Fatal(err)
		}
		made := int64(0)
		for _, stage := range got["recall.follow"].Stages {
			if stage.Name == "merge" {
				made += int64(stage.Times)
			}
		}
		return got["recall.follow"].Counts, made
	}
	fine := func() int { return 1 }
	if n, _ := told(fine); n["merges-refused"] != 1 {
		t.Error("no room:", n)
	}
	free = 1 << 40
	if n, _ := told(func() int { return critical }); n["merges-deferred"] !=
		1 {
		t.Error("short at the start:", n)
	}
	asked := 0
	if n, _ := told(func() int {
		if asked++; asked == 1 {
			return 1
		}
		return critical
	}); n["merges-deferred"] != 1 || n["merges"] != 0 {
		t.Error("short part way:", n)
	}
	if n, made := told(fine); made < 1 || n["merges"] != made {
		t.Error(made, "merges were made:", n)
	}
}

// TestAMergeRestsOnlyWhenPressed yields with no search running, on a
// machine with memory and then on one pressed for it.
//
//	tests: Recall.yield
//	behaviour: a merge rests while memory is pressed, and not otherwise
//	anti-test of: TestMergeGivesWay
//	ft:id=karl.recall.maintain.pressed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAMergeRestsOnlyWhenPressed(t *testing.T) {
	t.Parallel()
	r := opened(t, nil, indexPath(t))
	for level, rest := range map[int]time.Duration{
		pressed - 1: 0, pressed: eased} {
		r.short = func() int { return level }
		w := &waiting{left: time.Second}
		if err := r.yield(context.Background(), w)(); err != nil ||
			w.waited != rest {
			t.Errorf("at %d rested %v, %v", level, w.waited, err)
		}
	}
}
