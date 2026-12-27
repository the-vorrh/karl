// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"pgregory.net/rapid"
)

// unsynced leaves a file to the system, which a test may.
func unsynced(*os.File) error { return nil }

// tiny has an index write a segment every few documents and after every
// change, merge them in
// pairs and rewrite one as soon as a little of it has changed.
func tiny(r *Recall) *Recall {
	r.flushBytes, r.stale, r.syncer = 2<<10, 2, unsynced
	r.reads, r.few = 4, 1
	r.policy = segment.Policy{Fan: 2, Unit: 4 << 10, Cap: 64 << 10}
	return r
}

// modelled is an index of the store held in memory alone and never written:
// what an index in segments is to answer as.
func modelled(t fatal, s Store, path string) *Recall {
	r, err := Open(context.Background(), s, path, Clock(still))
	if err != nil {
		t.Fatal(err)
	}
	keptUp(t, r)
	return r
}

// keptUp brings a model up to the store, writing nothing.
func keptUp(t fatal, r *Recall) {
	ctx := context.Background()
	for range tries {
		settled, err := r.pass(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		if settled {
			break
		}
	}
	if len(r.current().pieces) > 0 {
		t.Fatal("the model wrote a segment")
	}
}

// more is what the changes of TestSegmentsAsOne add to those of narrowing.
var more = []func(h *history, t *rapid.T){
	// A path named from somewhere the session has moved to.
	func(h *history, t *rapid.T) {
		to := h.some(t, "to")
		cwd := rapid.SampledFrom([]string{"/w", "/w/sub"}).Draw(t, "cwd")
		at := 300_000 + h.n
		h.put(t, to, h.fresh(t, at, moved(cwd)))
		e := call("Bash", `{"command":"cat a.go sub/b.go"}`)
		h.put(t, to, h.fresh(t, at+1, e))
	},
	// An event said again otherwise, under the same key.
	func(h *history, t *rapid.T) {
		of := h.some(t, "of")
		items := slices.Clone(h.items[of.Key])
		if len(items) == 0 {
			return
		}
		at := rapid.IntRange(0, len(items)-1).Draw(t, "change")
		items[at].Event = turn("ant otter said again")
		err := h.store.Replace(context.Background(), of, items)
		if errors.Is(err, store.ErrShared) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		h.items[of.Key] = items
	},
}

// spoken are words to ask of a history: some of what its events say.
func (h *history) spoken() []string {
	seen := map[string]bool{"ant": true, "otter": true, "said": true}
	for _, items := range h.items {
		for _, i := range items[:min(len(items), 4)] {
			words := strings.Fields(indexed(i.Event))
			for _, w := range words[:min(len(words), 3)] {
				seen[strings.ReplaceAll(w, `"`, "")] = true
			}
		}
	}
	var all []string
	for w := range seen {
		all = append(all, w)
	}
	slices.Sort(all)
	return all
}

// compared asks two indexes the same things and holds the answers equal:
// what is found, in what order, at what scores, and what is counted.
func (h *history) compared(t *rapid.T, model *Recall, words []string) {
	ctx := context.Background()
	span := h.drawSpan(t)
	if rapid.IntRange(0, 3).Draw(t, "said?") == 0 {
		span.Said = []stream.Speaker{stream.Speaker(
			rapid.IntRange(1, 3).Draw(t, "speaker"))}
	}
	query := strings.Join(rapid.SliceOfN(rapid.SampledFrom(words), 0, 3).
		Draw(t, "query"), " ")
	if rapid.IntRange(0, 4).Draw(t, "phrase?") == 0 {
		query = `"` + query + `"`
	}
	limit := rapid.IntRange(1, 12).Draw(t, "limit")
	got, err := h.recall.Find(ctx, query, span, limit)
	want, err2 := model.oldFind(ctx, query, span, limit)
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%q in %+v: %v %v\ngot  %+v\nwant %+v", query, span,
			err, err2, got, want)
	}
	h.comparedPaths(t, model, span)
}

// comparedPaths holds what two indexes say of a path, and of what could not
// be read, to be equal.
func (h *history) comparedPaths(
	t *rapid.T, model *Recall, span stream.Span,
) {
	ctx := context.Background()
	asked := Asked{Path: rapid.SampledFrom([]string{"a.go", "/w/a.go",
		"/w/sub/b.go", "b.go", "go.mod"}).Draw(t, "path"),
		Mentions: rapid.Bool().Draw(t, "mentions")}
	got, err := h.recall.Naming(ctx, asked, span, 9)
	want, err2 := model.Naming(ctx, asked, span, 9)
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v in %+v: %v %v\ngot  %+v\nwant %+v", asked, span,
			err, err2, got, want)
	}
	unread, err := h.recall.Unreadable(ctx, span)
	wanted, err2 := model.Unreadable(ctx, span)
	if err != nil || err2 != nil || !reflect.DeepEqual(unread, wanted) {
		t.Fatalf("unreadable in %+v: %+v, want %+v", span, unread, wanted)
	}
}

// reopened closes the index and opens it again, as a restart does.
func (h *history) reopened(t *rapid.T) {
	if rapid.IntRange(0, 7).Draw(t, "restart") > 0 {
		return
	}
	if err := h.recall.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := Open(context.Background(), h.store, h.path, Clock(still))
	if err != nil {
		t.Fatal(err)
	}
	h.recall = tiny(r)
}

// cutUp is a generated history whose index is in many segments.
func cutUp(t *testing.T) *history {
	h := generated(t)
	h.path = filepath.Join(t.TempDir(), "cut")
	h.recall = tiny(opened(t, h.store, h.path))
	h.recall.now = still
	follow(t, h.recall)
	return h
}

// TestSegmentsAsOne changes a history in every way, with an index that
// writes, merges and rewrites segments as it follows, and is now and then
// closed. It answers as the old find does over an index in memory that
// followed it.
//
//	tests: Recall.Follow, Recall.flush, Recall.merges, Recall.gather
//	behaviour: how the index is cut up makes no difference to an answer
//	anti-test of: TestDamaged
//	ft:id=karl.recall.pieces.as_one
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestSegmentsAsOne(t *testing.T) {
	t.Parallel()
	h := cutUp(t)
	model := modelled(t, h.store, filepath.Join(t.TempDir(), "m"))
	all, most := append(slices.Clone(changes), more...), 0
	rapid.Check(t, func(rt *rapid.T) {
		for range rapid.IntRange(1, 4).Draw(rt, "changes") {
			rapid.SampledFrom(all).Draw(rt, "change")(h, rt)
			follow(t, h.recall)
			keptUp(rt, model)
		}
		h.reopened(rt)
		follow(t, h.recall)
		words := h.spoken()
		for range 4 {
			h.compared(rt, model, words)
		}
		most = max(most, len(h.recall.current().pieces))
	})
	if most < 3 {
		t.Error("never in more than", most, "segments")
	}
}

// TestRemovedAsRebuilt removes and replaces events, which the index takes
// out of its segments without being built again. It answers as one built
// afresh does: the same scores, to the last bit.
//
//	tests: Recall.reap, state.bury, Part.Without
//	behaviour: what is removed counts for nothing, as after a rebuild
//	ft:id=karl.recall.pieces.removed
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSegmentsAsOne
//	added: 2026-12-23
func TestRemovedAsRebuilt(t *testing.T) {
	t.Parallel()
	h := cutUp(t)
	// An event of its own, a new name, a session left holding less, a
	// path from elsewhere and an event said again.
	some := []func(h *history, t *rapid.T){
		changes[0], changes[1], changes[5], more[0], more[1]}
	models := t.TempDir()
	rapid.Check(t, func(rt *rapid.T) {
		rapid.SampledFrom(some).Draw(rt, "change")(h, rt)
		follow(t, h.recall)
		model := modelled(rt, h.store, filepath.Join(models, "m"))
		words := h.spoken()
		for range 3 {
			h.compared(rt, model, words)
		}
	})
}

// worded is a past with many short events, some calls among them.
func worded(t *testing.T, events int) *past {
	p := emptied(t)
	for i := range events {
		p.put("teal " + []string{"bird", "duck", "wing"}[i%3])
		if i%9 == 0 {
			p.give("one", p.item(base, call("Read", `{"path":"a.go"}`)))
		}
	}
	return p
}

// same checks that an index answers as the model does.
func same(t *testing.T, r, model *Recall) {
	t.Helper()
	ctx := context.Background()
	for _, query := range []string{"teal", "duck wing", ""} {
		got := find(t, r, query, 7)
		if want := find(t, model, query, 7); !reflect.DeepEqual(got,
			want) {
			t.Errorf("%q: got %+v, want %+v", query, got, want)
		}
	}
	got, err := r.Naming(ctx, Asked{Path: "a.go"}, stream.Span{}, 3)
	want, err2 := model.Naming(ctx, Asked{Path: "a.go"}, stream.Span{}, 3)
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("naming: %v %v: got %+v, want %+v", err, err2, got, want)
	}
}

// stoppedAt follows with an index whose writing stops at its n-th sync, as
// the process ending there would, and says whether it got so far.
func stoppedAt(t *testing.T, s Store, path string, n int) (stopped bool) {
	t.Helper()
	r := tiny(opened(t, s, path))
	steps := 0
	r.syncer = func(*os.File) error {
		if steps++; steps == n {
			panic("stopped")
		}
		return nil
	}
	defer func() { stopped = recover() != nil }()
	follow(t, r)
	return false
}

// TestStopAtEachStep stops a build at each sync of its flushes, merges and
// manifests in turn, and opens what is left: following takes it up, and it
// answers as it should.
//
//	tests: Recall.flush, Recall.merge, Recall.commit, Open, Follow
//	behaviour: whenever the writer stops, the index is made good
//	anti-test of: TestSegmentsAsOne
//	ft:id=karl.recall.pieces.stopped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestStopAtEachStep(t *testing.T) {
	t.Parallel()
	p := worded(t, 30)
	model := modelled(t, p.store, indexPath(t))
	n := 1
	for ; n < 200; n++ {
		path := indexPath(t)
		if !stoppedAt(t, p.store, path, n) {
			break
		}
		r := tiny(opened(t, p.store, path))
		follow(t, r)
		same(t, r, model)
		if left := inFolder(t, path); len(left) != 1+
			len(r.current().pieces) {
			t.Fatalf("stopped at %d, left %v", n, left)
		}
	}
	if n < 20 || n == 200 {
		t.Error("there were", n-1, "steps to stop at")
	}
}

// searching asks until done is closed, and complains of anything wrong.
func searching(t *testing.T, r *Recall, done chan struct{}) {
	ctx := context.Background()
	for {
		a, err := r.Find(ctx, "teal duck", stream.Span{}, 3)
		_, err2 := r.Find(ctx, "", stream.Span{
			Said: []stream.Speaker{stream.Unknown}}, 2)
		_, err3 := r.Naming(ctx, Asked{Path: "a.go"}, stream.Span{}, 2)
		if err != nil || err2 != nil || err3 != nil {
			t.Error(err, err2, err3)
			return
		}
		for _, f := range a.Found {
			if !strings.HasPrefix(f.Snippet, "teal") {
				t.Errorf("found %q", f.Snippet)
				return
			}
		}
		select {
		case <-done:
			return
		default:
		}
	}
}

// TestFindThroughMerges searches without pause while the index is written
// and merged under the searches, for the race detector: none may read a
// segment that has been let go.
//
//	tests: Recall.Find, Recall.merges, Segment.Release
//	behaviour: searches run safely through merges
//	ft:id=karl.recall.pieces.through_merges
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestFindThroughMerges(t *testing.T) {
	t.Parallel()
	p := worded(t, 24)
	r := tiny(opened(t, p.store, indexPath(t)))
	follow(t, r)
	done := make(chan struct{})
	var waiting sync.WaitGroup
	for range 2 {
		waiting.Go(func() { searching(t, r, done) })
	}
	for i := range 30 {
		p.put("teal duck", "teal bird", "teal wing")
		if i%7 == 6 {
			p.drop(p.held["one"][i].Key)
		}
		follow(t, r)
	}
	close(done)
	waiting.Wait()
	same(t, r, modelled(t, p.store, indexPath(t)))
}

// TestCutUnderAnIndex cuts a segment an index has open. A search of it is
// an error and not the end of the process, and the next follow reads its
// events again.
//
//	tests: Recall.faulted, Recall.recheck, Recall.repair
//	behaviour: a fault in a segment is an error, and then made good
//	ft:id=karl.recall.pieces.cut_under
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestDamaged
//	added: 2026-12-23
func TestCutUnderAnIndex(t *testing.T) {
	t.Parallel()
	p := worded(t, 12)
	path := indexPath(t)
	r := tiny(opened(t, p.store, path))
	r.flushBytes = flushBytes
	follow(t, r)
	cut := r.current().pieces[0].segment().Path()
	if err := os.Truncate(cut, 0); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, err := r.Find(ctx, "teal", stream.Span{}, 3)
	if !errors.Is(err, segment.ErrDamaged) {
		t.Fatal("searched a cut segment:", err)
	}
	follow(t, r)
	same(t, r, modelled(t, p.store, indexPath(t)))
}

// TestNoRoom has too little disk for a merge, which is then not made.
//
//	tests: Disk, Recall.room, Recall.Bytes, Recall.Segments
//	behaviour: merging stops short of the free disk that is to be left
//	ft:id=karl.recall.pieces.no_room
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSegmentsAsOne
//	added: 2026-12-23
func TestNoRoom(t *testing.T) {
	t.Parallel()
	p := worded(t, 18)
	free, unread := uint64(1000), error(nil)
	r := tiny(opened(t, p.store, indexPath(t)))
	Disk(func() (uint64, error) { return free, unread }, 1000)(r)
	follow(t, r)
	apart := len(r.current().pieces)
	if apart < 3 || r.Bytes() == 0 || r.Segments() != int64(apart) {
		t.Fatal("segments:", apart, r.Bytes())
	}
	// A disk that cannot be read does not stop a merge.
	unread = errDown
	follow(t, r)
	if now := len(r.current().pieces); now >= apart {
		t.Error("not merged:", now)
	}
}

// TestMergeGivesWay pauses a merge while memory is short and searches run:
// it waits no longer than its patience, is then given up if memory is still
// critical, and ends with its context.
//
//	tests: Recall.yield, waiting.rest
//	behaviour: a merge waits a bounded time, then goes on or is given up
//	ft:id=karl.recall.pieces.gives_way
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestMergeGivesWay(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	r := opened(t, nil, indexPath(t))
	level := pressed
	r.short = func() int { return level }
	r.searching.Add(1)
	w := &waiting{left: 3 * time.Millisecond}
	for range 3 {
		if err := r.yield(ctx, w)(); err != nil {
			t.Fatal("searches alone end nothing:", err)
		}
	}
	if w.left != 0 || w.waited != 3*time.Millisecond || w.pauses != 1 {
		t.Errorf("waited %+v", *w)
	}
	level = critical
	if err := r.yield(ctx, w)(); !errors.Is(err, errShort) {
		t.Error("critical with no patience left:", err)
	}
	cancel()
	level = pressed
	if err := r.yield(ctx, w)(); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

// merged follows a past with an index that merges in pairs, on a machine
// whose memory short reports, and gives what the follow counted.
func merged(
	t *testing.T, r *Recall, short func() int,
) map[string]int64 {
	t.Helper()
	got := map[string]measure.Story{}
	r.short, r.patience = short, time.Millisecond
	if err := r.Follow(kept(got)); err != nil {
		t.Fatal(err)
	}
	return got["recall.follow"].Counts
}

// TestFollowWhileShort follows while memory is critical, at the start and
// from part way through a merge. Following goes on: all of it is found, no
// merge is waited for, and none half made is left. The merges are made once
// memory is not short.
//
//	tests: Recall.merges, Recall.merge, Recall.yield
//	behaviour: following never stops for a merge
//	ft:id=karl.recall.pieces.follow_while_short
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSegmentsAsOne
//	added: 2026-12-23
func TestFollowWhileShort(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put(strings.Fields(strings.Repeat("teal ", 600))...)
	for _, fine := range []int{0, 1} {
		path := indexPath(t)
		r := tiny(opened(t, p.store, path))
		r.reads, r.flushBytes = 150, 1
		asked := 0
		counts := merged(t, r, func() int {
			if asked++; asked <= fine {
				return 1
			}
			return critical
		})
		apart := len(r.current().pieces)
		// Given the one fine answer, a merge is begun, waits and is
		// given up.
		if counts["merge-waits"] != int64(fine) {
			t.Errorf("after %d, waited: %v", fine, counts)
		}
		if counts["merges-deferred"] < 1 || counts["merges"] > 0 ||
			apart != 4 || find(t, r, "teal", 1).Total != 600 ||
			len(inFolder(t, path)) != 1+apart {
			t.Errorf("after %d: %v, %d apart, %v", fine, counts,
				apart, inFolder(t, path))
		}
		counts = merged(t, r, func() int { return 1 })
		if counts["merges"] < 1 || len(r.current().pieces) >= apart {
			t.Error("not merged once there was memory:", counts)
		}
	}
}
