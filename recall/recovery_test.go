// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/stream"
)

// segmentsAt are the paths of the segment files of an index, in order.
func segmentsAt(t *testing.T, at string) []string {
	t.Helper()
	var all []string
	for _, name := range inFolder(t, at) {
		if strings.HasSuffix(name, ".kseg") {
			all = append(all, filepath.Join(at, name))
		}
	}
	return all
}

// flip changes one byte of a file.
func flip(t *testing.T, path string, at int) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b[at] ^= 0xff
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// foxes is how many turns a scarred index has.
const foxes = 600

// scarred is an index of a segment longer than what is checked when it is
// opened, with a byte then changed where only a walk reads it, and of one
// that stays sound.
func scarred(t *testing.T) *Recall {
	t.Helper()
	p := emptied(t)
	words := make([]string, foxes)
	for i := range words {
		words[i] = "fox"
	}
	p.put(words...)
	p.add(call("Read", `{"file_path":"/w/a.go"}`))
	at := indexPath(t)
	follow(t, opened(t, p.store, at))
	p.put("newt")
	follow(t, opened(t, p.store, at))
	r := opened(t, p.store, at)
	if len(r.current().pieces) != 2 || len(r.current().holes) != 0 {
		t.Fatal("not two sound segments")
	}
	flip(t, segmentsAt(t, at)[0], 20<<10)
	return r
}

// asksFail has a search and the latest of a speaker's words each meet the
// fault.
func asksFail(t *testing.T, r *Recall) {
	t.Helper()
	ctx := context.Background()
	for query, span := range map[string]stream.Span{
		"fox": {}, "": {Said: []stream.Speaker{stream.Person}},
	} {
		if _, err := r.Find(ctx, query, span, 3); !errors.Is(err,
			segment.ErrDamaged) {
			t.Fatalf("%q: %v", query, err)
		}
	}
}

// madeGood checks that an index has all of a scarred one again, and says
// nothing is missing.
func madeGood(t *testing.T, r *Recall) {
	t.Helper()
	got := find(t, r, "fox", 3)
	named, err := r.Naming(context.Background(), Asked{Path: "a.go"},
		stream.Span{}, 3)
	if err != nil || got.Total != foxes || got.Rereading ||
		find(t, r, "newt", 3).Total != 1 || named.Total != 1 ||
		len(r.current().holes) != 0 {
		t.Fatal(err, got.Total, got.Rereading, named.Total,
			r.current().holes)
	}
}

// misfiled changes what a segment of the index at a path notes of one of
// its documents, one far enough in that opening reads it for nothing else.
func misfiled(t *testing.T, path string, hurt func(*note, *caller)) {
	t.Helper()
	file := segmentsAt(t, path)[0]
	s, err := segment.Open(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	id, _, was := s.Doc(400)
	n, c := decodeNote(was), decodeCall(id, was)
	was = slices.Clone(was)
	s.Release()
	hurt(&n, &c)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(b, was)
	if at < 16<<10 {
		t.Fatal("the document is read whatever fits does, at", at)
	}
	copy(b[at:], fields(n, c))
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestWhatDoesNotFitIsFoundOnOpening opens indexes where a document points
// at a session, a set, a tool or a directory there is not.
//
//	tests: piece.fits, Recall.load, Recall.repair
//	behaviour: a segment that does not fit is read again, and said to be
//	anti-test of: TestReopen
//	ft:id=karl.recall.recovery.misfiled
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestWhatDoesNotFitIsFoundOnOpening(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	words := make([]string, foxes)
	for i := range words {
		words[i] = "fox"
	}
	p.put(words...)
	p.add(call("Read", `{"file_path":"/w/a.go"}`))
	sound := indexPath(t)
	follow(t, opened(t, p.store, sound))
	p.put("newt")
	follow(t, opened(t, p.store, sound))
	for what, hurt := range map[string]func(*note, *caller){
		"session":   func(n *note, _ *caller) { n.session = 100 },
		"set":       func(n *note, _ *caller) { n.held = 100 },
		"tool":      func(_ *note, c *caller) { c.tool = 100 },
		"directory": func(_ *note, c *caller) { c.dir = 100 },
	} {
		path := indexPath(t)
		if err := os.CopyFS(path, os.DirFS(sound)); err != nil {
			t.Fatal(err)
		}
		misfiled(t, path, hurt)
		r := opened(t, p.store, path)
		if got := find(t, r, "fox", 3); !got.Rereading ||
			len(r.current().holes) != 1 {
			t.Fatal(what, "was not found:", r.current().holes)
		}
		follow(t, r)
		madeGood(t, r)
	}
}

// TestAFaultMetLateIsMadeGood searches an index whose segment was damaged
// after it was opened. The next follow checks every segment, finds which,
// and reads its events again.
//
//	tests: Recall.faulted, Recall.recheck, state.verify, Recall.repair
//	behaviour: damage a search meets is found and read again
//	ft:id=karl.recall.recovery.late
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestDamaged
//	added: 2026-12-23
func TestAFaultMetLateIsMadeGood(t *testing.T) {
	t.Parallel()
	// Once with the manifest sound, and once with that lost too, when all
	// is read again.
	for _, lost := range []bool{false, true} {
		r := scarred(t)
		asksFail(t, r)
		if lost {
			spoil(t, r.path, "manifest")
		}
		follow(t, r)
		madeGood(t, r)
	}
}

// TestDamageBetweenWalks damages a segment between the first walk of a
// search and the second.
//
//	tests: Recall.gather, gathered.walked
//	behaviour: a fault in any walk is an error, never a short answer
//	ft:id=karl.recall.recovery.between_walks
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAFaultMetLateIsMadeGood
//	added: 2026-12-23
func TestDamageBetweenWalks(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox one", "fox two")
	p.add(call("Read", `{"file_path":"/w/a.go"}`))
	r := fresh(t, p)
	calls := 0
	r.walking = func() {
		if calls++; calls == 2 {
			err := os.Truncate(r.current().pieces[0].segment().Path(), 0)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	a, err := r.Find(context.Background(), "fox", stream.Span{}, 3)
	if !errors.Is(err, segment.ErrDamaged) || a.Found != nil {
		t.Fatal(err, len(a.Found))
	}
	r.walking = func() {}
	_, err = r.Naming(context.Background(), Asked{Path: "a.go"},
		stream.Span{}, 3)
	if !errors.Is(err, segment.ErrDamaged) {
		t.Error("a path was looked up in a cut segment:", err)
	}
}

// ending is a context that ends once it has been asked so many times
// whether it has.
type ending struct {
	context.Context
	left *atomic.Int64
}

// Err says so.
func (e ending) Err() error {
	if e.left.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

// TestCheckingCutShortIsDoneAgain ends the follow that follows a fault at
// every place it asks whether to, one place further each time.
//
//	tests: Recall.recheck, state.verify, Recall.repair, Recall.refill
//	behaviour: a check or repair cut short anywhere is finished later
//	ft:id=karl.recall.recovery.cut_short
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAFaultMetLateIsMadeGood
//	added: 2026-12-23
func TestCheckingCutShortIsDoneAgain(t *testing.T) {
	t.Parallel()
	r := scarred(t)
	asksFail(t, r)
	cuts := 0
	for ; cuts < 500; cuts++ {
		left := &atomic.Int64{}
		left.Store(int64(cuts))
		err := r.Follow(ending{context.Background(), left})
		if err == nil {
			break
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatal(cuts, err)
		}
	}
	if cuts < 5 || cuts == 500 {
		t.Fatal("cut short", cuts, "times")
	}
	madeGood(t, r)
}

// TestARepairThatFailsIsTriedAgain has the store and then the disk fail as
// a lost segment is read again.
//
//	tests: Recall.repair, Recall.refill
//	behaviour: what could not be repaired is said, kept and tried again
//	ft:id=karl.recall.recovery.repair_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAFaultMetLateIsMadeGood
//	added: 2026-12-23
func TestARepairThatFailsIsTriedAgain(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox one", "fox two")
	at := indexPath(t)
	follow(t, opened(t, p.store, at))
	spoil(t, at, "cut")
	failing := false
	r := opened(t, hooks{after: func(int64, []stream.Kind) error {
		if failing {
			return errDown
		}
		return nil
	}}.over(t, p.store), at)
	ctx := context.Background()
	short := func(how string) {
		t.Helper()
		if err := r.Follow(ctx); !errors.Is(err, errDown) {
			t.Fatal(how, err)
		}
		if a := find(t, r, "walrus", 3); !a.Rereading {
			t.Error(how, "and nothing said it may be short")
		}
	}
	failing = true
	short("the store")
	// The disk fails as a full memory is written, and then again with
	// that still in memory.
	failing, r.flushBytes, r.syncer = false, 1, refusing
	short("the disk, part way")
	short("the disk, at once")
	r.flushBytes, r.syncer = flushBytes, segment.Sync
	follow(t, r)
	wants(t, r, "fox", "fox one", "fox two")
	if r.Rereading() {
		t.Error("still rereading")
	}
	// When only the writing of what was read again fails, it is all in
	// memory, so nothing is missing from an answer. With one segment
	// lost, there is nothing left to read after it.
	at = indexPath(t)
	follow(t, opened(t, p.store, at))
	spoil(t, at, "cut")
	r = opened(t, p.store, at)
	r.syncer = refusing
	if err := r.Follow(ctx); !errors.Is(err, errDown) || r.Rereading() {
		t.Fatal("at the end:", err, r.Rereading())
	}
	wants(t, r, "fox", "fox one", "fox two")
	r.syncer = segment.Sync
	follow(t, r)
	wants(t, r, "fox", "fox one", "fox two")
}

// TestRepairKeepsWhatCouldNotBeRead loses the segment of a history with a
// damaged session and a gap in it.
//
//	tests: Recall.refill, state.place, Recall.spoilt
//	behaviour: what was damaged or missing is still counted after a repair
//	ft:id=karl.recall.recovery.damage_kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestARepairThatFailsIsTriedAgain
//	added: 2026-12-23
func TestRepairKeepsWhatCouldNotBeRead(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox one")
	p.in("bad", "fox two", "fox three")
	p.add(gapped())
	p.put("fox four")
	p.spoil("bad")
	at := indexPath(t)
	counted := func(r *Recall) []int {
		t.Helper()
		follow(t, r)
		a := find(t, r, "fox", 9)
		gaps, err := r.Unreadable(context.Background(), stream.Span{})
		if err != nil {
			t.Fatal(err)
		}
		return []int{a.Total, a.Damaged, gaps.N}
	}
	want := counted(opened(t, p.store, at))
	spoil(t, at, "cut")
	got := counted(opened(t, p.store, at))
	if !slices.Equal(got, want) || !slices.Equal(want, []int{2, 2, 1}) {
		t.Errorf("found, damaged and gaps were %v, are %v", want, got)
	}
}

// TestAnotherWritersWorkIsTakenUp follows with one index after another on
// the same folder has, and after the other has left it something unusable.
//
//	tests: Recall.adopt
//	behaviour: a writer reads on from where another got to
//	ft:id=karl.recall.recovery.adopt
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestTwoProcesses
//	added: 2026-12-23
func TestAnotherWritersWorkIsTakenUp(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox one")
	at := indexPath(t)
	var asked []int64
	first := opened(t, hooks{after: func(id int64, _ []stream.Kind) error {
		asked = append(asked, id)
		return nil
	}}.over(t, p.store), at)
	follow(t, first)
	p.put("fox two")
	second := opened(t, p.store, at)
	follow(t, second)
	p.put("fox three")
	asked = nil
	follow(t, first)
	wants(t, first, "fox", "fox one", "fox three", "fox two")
	if len(asked) == 0 || asked[0] != second.current().last {
		t.Error("read on from", asked, "not", second.current().last)
	}
	err := segment.Commit(filepath.Join(at, manifestName),
		segment.Manifest{Seq: 100, State: []byte{keptVersion + 1}},
		unsynced)
	if err != nil {
		t.Fatal(err)
	}
	p.put("fox four")
	follow(t, first)
	wants(t, first, "fox", "fox four", "fox one", "fox three", "fox two")
	// What it wrote over that is read by the next to come.
	wants(t, opened(t, p.store, at), "fox", "fox four", "fox one",
		"fox three", "fox two")
}

// wider puts a sound segment of documents of another width where one was.
func wider(t *testing.T, path string) {
	t.Helper()
	w, err := segment.Create(path, 1, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	w.Doc(1, 1, []byte{1})
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	s.Release()
}

// TestASegmentNotTheOneNamedIsReadAgain changes the files about, or puts a
// sound segment of another kind in one's place.
//
//	tests: Recall.opened, piece.takes, newPiece
//	behaviour: a segment that is not what the manifest names is read again
//	ft:id=karl.recall.recovery.wrong_segment
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestDamaged
//	added: 2026-12-23
func TestASegmentNotTheOneNamedIsReadAgain(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	for how, change := range map[string]func(files []string){
		"swapped": func(files []string) {
			aside := files[0] + ".aside"
			err := errors.Join(os.Rename(files[0], aside),
				os.Rename(files[1], files[0]),
				os.Rename(aside, files[1]))
			if err != nil {
				t.Fatal(err)
			}
		},
		"of another width": func(files []string) { wider(t, files[0]) },
	} {
		at := indexPath(t)
		p.in(how, "fox "+how)
		follow(t, opened(t, p.store, at))
		p.in(how, "newt "+how)
		follow(t, opened(t, p.store, at))
		change(segmentsAt(t, at))
		r := opened(t, p.store, at)
		if len(r.current().holes) == 0 {
			t.Fatal(how, "was taken as it is")
		}
		follow(t, r)
		for _, word := range []string{"fox", "newt"} {
			if a := find(t, r, word+" "+how, 9); !slices.Contains(
				texts(a), word+" "+how) || a.Rereading {
				t.Error(how, "lost", word, texts(a))
			}
		}
	}
}

// TestALeftOfAnotherSegmentIsNotTaken gives a segment what a manifest
// might say of another.
//
//	tests: piece.takes
//	behaviour: what names documents a segment has not is not believed
//	ft:id=karl.recall.recovery.left
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestALeftOfAnotherSegmentIsNotTaken(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox one", "fox two")
	of := fresh(t, p).current().pieces[0]
	sound := left{span: span{of.first, of.last},
		changed: map[int]change{}}
	for what, c := range map[string]struct {
		l    left
		want bool
	}{
		"its own":       {sound, true},
		"another first": {left{span: span{of.first + 1, of.last}}, false},
		"another last":  {left{span: span{of.first, of.last + 1}}, false},
		"dead before":   {left{span: sound.span, dead: []int{-1}}, false},
		"dead past":     {left{span: sound.span, dead: []int{2}}, false},
		"changed before": {left{span: sound.span,
			changed: map[int]change{-1: {}}}, false},
		"changed past": {left{span: sound.span,
			changed: map[int]change{2: {}}}, false},
	} {
		one := &piece{part: of.part, first: of.first, last: of.last}
		if got := one.takes(c.l); got != c.want {
			t.Error(what, got)
		}
	}
}
