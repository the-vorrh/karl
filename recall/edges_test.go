// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// TestAWaitForATurnEndsWithItsContext asks, with the one turn to walk
// taken, questions that are then given up.
//
//	tests: Recall.turn, Recall.match, Recall.lastSaid, Recall.Naming
//	behaviour: a question given up while waiting says so and takes no turn
//	ft:id=karl.recall.edges.turn
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAWaitForATurnEndsWithItsContext(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox")
	r := fresh(t, p)
	r.turns <- struct{}{}
	ctx, give := context.WithCancel(context.Background())
	give()
	_, one := r.Find(ctx, "fox", stream.Span{}, 3)
	_, two := r.Find(ctx, "", stream.Span{
		Said: []stream.Speaker{stream.Person}}, 3)
	_, three := r.Naming(ctx, Asked{Path: "a.go"}, stream.Span{}, 3)
	for i, err := range []error{one, two, three} {
		if !errors.Is(err, context.Canceled) {
			t.Error(i, err)
		}
	}
	<-r.turns
	wants(t, r, "fox", "fox")
}

// TestAGoneMatchNarrowsItsMoment removes the best of an earlier moment
// after it was followed.
//
//	tests: walk.bounds, gathered.lose
//	behaviour: a line's times and count leave out a match that has gone
//	ft:id=karl.recall.edges.narrows
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestAGoneMatchNarrowsItsMoment(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.hold(base, turn("fox first"), "one")
	p.hold(base.Add(time.Minute), turn("fox second"), "one")
	p.hold(base.Add(10*time.Hour), turn("fox later"), "one")
	r := fresh(t, p)
	p.drop(p.held["one"][1].Key)
	for _, f := range find(t, r, "fox", 9).Found {
		if said(f) == "fox first" && (f.Matches != 1 ||
			!f.First.Equal(base) || !f.Last.Equal(base)) {
			t.Error(f.Matches, f.First, f.Last)
		}
	}
	wants(t, r, "fox", "fox first", "fox later")
}

// TestABusyMomentIsCountedWhole has more matches in a moment than are
// kept to stand for it, and one with no time.
//
//	tests: walk.member, moment.bounds
//	behaviour: every match of a moment counts, and no time stays none
//	ft:id=karl.recall.edges.moments
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestABusyMomentIsCountedWhole(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	for i := range 3 * spareMembers {
		p.hold(base.Add(-time.Duration(i)*time.Second), turn("fox"), "one")
	}
	p.hold(time.Time{}, turn("newt undated"), "one")
	r := fresh(t, p)
	a := find(t, r, "fox", 9)
	if a.Moments != 1 || len(a.Found) != 1 ||
		a.Found[0].Matches != 3*spareMembers {
		t.Fatal(a.Moments, a.Total, a.Found[0].Matches)
	}
	dateless := false
	typed := stream.Span{Said: []stream.Speaker{stream.Person}}
	for _, f := range asked(t, r, "", typed, 99).Found {
		if said(f) == "newt undated" {
			dateless = f.First.IsZero() && f.Last.IsZero()
		}
	}
	if !dateless {
		t.Error("the undated was not given, or was given a date")
	}
}

// TestMadeAgainUnderAFollow makes the store again as a follow reads how its
// sessions stand, at each time it does, and between follows of an index
// with nothing in it.
//
//	tests: Recall.pass, Recall.bring, Recall.sync, Recall.start
//	behaviour: a store made again at any moment is read again, and right
//	ft:id=karl.recall.edges.made_again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestMadeAgainUnderAFollow(t *testing.T) {
	t.Parallel()
	for when := 1; when <= 3; when++ {
		p := emptied(t)
		p.put("fox one")
		calls := -100
		r := opened(t, hooks{standing: func() error {
			if calls++; calls == when {
				rekeyed(p)
			}
			return nil
		}}.over(t, p.store), indexPath(t))
		follow(t, r)
		p.put("fox two")
		calls = 0
		follow(t, r)
		follow(t, r)
		wants(t, r, "fox", "fox one", "fox two")
	}
	p := emptied(t)
	p.add(of(vulturev1.TurnKind_TURN_KIND_HARNESS, "put in"))
	r := fresh(t, p)
	rekeyed(p)
	follow(t, r)
	p.in("two", "fox after")
	follow(t, r)
	wants(t, r, "fox", "fox after")
}

// TestWhatIsKeptComesBackOrIsRefused writes what a manifest keeps of an
// index with something of every sort in it, and reads it back, sound and
// then wrong in each way.
//
//	tests: encode, decode, state.decodeLeft, state.sound
//	behaviour: a state is read back as written, or refused
//	ft:id=karl.recall.edges.kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestWhatIsKeptComesBackOrIsRefused(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox one")
	p.add(gapped())
	p.in("bad", "fox two")
	p.spoil("bad")
	st := fresh(t, p).current()
	st.orphans[999] = true
	st.pieces[0].own()[0] = change{0, 0}
	got, lefts, err := decode(encode(st, 0), 1)
	if err != nil || !got.orphans[999] || len(got.gaps) != 1 ||
		len(got.damaged) != 1 || lefts[0].changed[0] != (change{}) {
		t.Fatal(err, got, lefts)
	}
	gap, lost := st.gaps[0].held, st.damaged[0].held
	for what, wrong := range map[string]func() []byte{
		"another version": func() []byte {
			b := encode(st, 0)
			b[0]++
			return b
		},
		"cut": func() []byte {
			b := encode(st, 0)
			return b[:len(b)-1]
		},
		"more after": func() []byte { return append(encode(st, 0), 0) },
		"a gap held by no set": func() []byte {
			st.gaps[0].held = 999
			return encode(st, 0)
		},
		"damage held by no set": func() []byte {
			st.damaged[0].held = 999
			return encode(st, 0)
		},
		"a change to no set": func() []byte {
			st.pieces[0].own()[0] = change{999, 0}
			return encode(st, 0)
		},
		"a change to no session": func() []byte {
			st.pieces[0].own()[0] = change{0, 999}
			return encode(st, 0)
		},
	} {
		st.gaps[0].held, st.damaged[0].held = gap, lost
		st.pieces[0].own()[0] = change{0, 0}
		if _, _, err := decode(wrong(), 1); !errors.Is(err, errUnusable) {
			t.Error(what, err)
		}
	}
}

// TestEveryWriteThatFails fails each write of an index to the disk in turn,
// as it follows a store made again, merging as it goes. Following later
// makes it whole.
//
//	tests: Recall.keep, Recall.commit, Recall.merges, Recall.merge, Recall.repair
//	behaviour: a write that fails anywhere is reported and made good
//	ft:id=karl.recall.edges.writes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestStopAtEachStep
//	added: 2026-12-23
func TestEveryWriteThatFails(t *testing.T) {
	t.Parallel()
	p := worded(t, 9)
	r := tiny(opened(t, p.store, indexPath(t)))
	follow(t, r)
	n := 1
	for ; n < 100; n++ {
		// A store made again is read into a second index, which takes
		// every sort of write.
		rekeyed(p)
		writes := 0
		r.syncer = func(*os.File) error {
			if writes++; writes == n {
				return errDown
			}
			return nil
		}
		err := r.Follow(context.Background())
		r.syncer = unsynced
		if err == nil {
			if writes >= n {
				t.Fatal("write", n, "failed, and nothing was said")
			}
			break
		}
		if !errors.Is(err, errDown) {
			t.Fatal(n, err)
		}
		follow(t, r)
		if a := find(t, r, "teal", 3); a.Total != 9 || a.Rereading {
			t.Fatal(n, "left", a.Total)
		}
	}
	if n < 4 || n == 100 {
		t.Error("failed", n-1, "writes")
	}
	same(t, r, modelled(t, p.store, indexPath(t)))
	// Segments that are lost are read again, which writes too.
	for n := 1; n < 100; n++ {
		at := indexPath(t)
		follow(t, tiny(opened(t, p.store, at)))
		spoil(t, at, "cut")
		r := tiny(opened(t, p.store, at))
		writes := 0
		r.syncer = func(*os.File) error {
			if writes++; writes == n {
				return errDown
			}
			return nil
		}
		err := r.Follow(context.Background())
		if err == nil && writes < n {
			break
		}
		if !errors.Is(err, errDown) {
			t.Fatal("repairing, write", n, "failed:", err)
		}
	}
}

// TestAMergeThatCannotWriteMemoryFirstSaysSo has segments due to merge
// while the newest is still in memory, and no disk to write it to.
//
//	tests: Recall.merges
//	behaviour: a merge that cannot begin is reported, and nothing is lost
//	ft:id=karl.recall.edges.merge_first
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestEveryWriteThatFails
//	added: 2026-12-23
func TestAMergeThatCannotWriteMemoryFirstSaysSo(t *testing.T) {
	t.Parallel()
	p := worded(t, 9)
	r := tiny(opened(t, p.store, indexPath(t)))
	r.policy.Fan = 100
	follow(t, r)
	p.put("teal last")
	r.policy.Fan, r.flushBytes, r.few, r.now = 2, flushBytes, 1<<30, still
	r.savedAt, r.syncer = still(), refusing
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
	r.syncer = unsynced
	follow(t, r)
	same(t, r, modelled(t, p.store, indexPath(t)))
}

// TestARebuildOfAStoreGoneIsBegunAfresh cuts short a rebuild, and makes the
// store again before it is taken up.
//
//	tests: Recall.resumed
//	behaviour: what was built of another store is not gone on with
//	ft:id=karl.recall.edges.resumed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestInterruptedRebuild
//	added: 2026-12-23
func TestARebuildOfAStoreGoneIsBegunAfresh(t *testing.T) {
	t.Parallel()
	p := worded(t, 8)
	path := indexPath(t)
	follow(t, opened(t, p.store, path))
	rekeyed(p)
	r := often(t, failAt(4).over(t, p.store), path)
	r.reads = 2
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
	if !slices.Contains(inFolder(t, path), buildName) {
		t.Fatal("no rebuild under way")
	}
	rekeyed(p)
	again := opened(t, p.store, path)
	follow(t, again)
	same(t, again, modelled(t, p.store, indexPath(t)))
}

// TestAnIndexThatCannotBeWritten puts things in the way of an index, or
// takes away leave to touch them.
//
//	tests: Recall.folder, Recall.discard, Recall.write, Recall.Close
//	behaviour: what stops an index being written is reported
//	ft:id=karl.recall.edges.no_leave
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAnIndexThatCannotBeWritten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := emptied(t)
	p.put("fox")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	shut := func(path string, mode os.FileMode) {
		must(os.Chmod(path, mode))
		t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
	}
	old := filepath.Join(t.TempDir(), "index")
	must(os.WriteFile(old, []byte(oldMagic), 0o600))
	must(os.WriteFile(old+".lock", nil, 0o600))
	// The old file unreadable, then its folder unlisted, then unwritable.
	for i, c := range []struct {
		path string
		mode os.FileMode
	}{{old, 0}, {filepath.Dir(old), 0o300}, {filepath.Dir(old), 0o500}} {
		must(os.Chmod(old, 0o600))
		shut(c.path, c.mode)
		if _, err := Open(ctx, p.store, old); !errors.Is(err,
			os.ErrPermission) {
			t.Error(i, "opened:", err)
		}
		must(os.Chmod(c.path, 0o700))
	}
	at := indexPath(t)
	r := opened(t, p.store, at)
	must(os.RemoveAll(at))
	must(os.WriteFile(at, []byte("not karl's"), 0o600))
	if err := r.Follow(ctx); !errors.Is(err, errForeign) {
		t.Error("followed over another's file:", err)
	}
	must(os.Remove(at))
	follow(t, r)
	p.put("fox again")
	shut(at, 0o500)
	if err := r.Follow(ctx); !errors.Is(err, os.ErrPermission) {
		t.Error("wrote where it may not:", err)
	}
	must(os.Chmod(at, 0o700))
	r.now, r.few = still, 1<<30
	r.savedAt = still()
	p.put("fox once more")
	follow(t, r)
	r.syncer = refusing
	if err := r.Close(); !errors.Is(err, errDown) {
		t.Error("closed with nothing written:", err)
	}
	must(os.Remove(at + ".lock"))
	must(os.Mkdir(at+".lock", 0o700))
	if err := r.Close(); err == nil {
		t.Error("closed with no lock to be had")
	}
}

// TestADamagedPathListIsDamage reads paths lists cut short, and naming a
// document there is not.
//
//	tests: steps, state.namedIn
//	behaviour: a paths list that cannot be true is damage, not a crash
//	ft:id=karl.recall.edges.path_lists
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=TestNothingNamedIsMissed
//	added: 2026-12-23
func TestADamagedPathListIsDamage(t *testing.T) {
	t.Parallel()
	err := segment.Guard(func() error {
		steps([]byte{0x80}, func(uint64) {})
		return nil
	})
	if !errors.Is(err, segment.ErrDamaged) {
		t.Error("cut short:", err)
	}
	w, err := segment.Create(filepath.Join(t.TempDir(), "s"), fieldsSize,
		unsynced)
	if err != nil {
		t.Fatal(err)
	}
	w.Doc(1, 1, fields(note{}, caller{}))
	w.Dict(pathsName)
	w.Add(pathKey("a.go"), appendSteps(nil, []uint64{5 << 1}))
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	one, err := newPiece(s)
	if err != nil {
		t.Fatal(err)
	}
	st := newState(0)
	st.pieces = []*piece{one}
	defer st.retire()
	err = segment.Guard(func() error {
		st.named("a.go")
		return nil
	})
	if !errors.Is(err, segment.ErrDamaged) {
		t.Error("a document past the end:", err)
	}
}

// faulty is a store with some of its reads made to fail.
type faulty struct {
	Store
	get      func(ids []int64) error
	holdings func() error
	standing func() error
}

// Get fails when get says.
func (f *faulty) Get(
	ctx context.Context, ids []int64,
) ([]store.Stored, error) {
	if f.get != nil {
		if err := f.get(ids); err != nil {
			return nil, err
		}
	}
	return f.Store.Get(ctx, ids)
}

// Holdings fails when holdings says.
func (f *faulty) Holdings(
	ctx context.Context, sids []int64,
) (map[int64][]int64, error) {
	if f.holdings != nil {
		if err := f.holdings(); err != nil {
			return nil, err
		}
	}
	return f.Store.Holdings(ctx, sids)
}

// Standing fails when standing says.
func (f *faulty) Standing(
	ctx context.Context,
) ([]store.Standing, error) {
	if f.standing != nil {
		if err := f.standing(); err != nil {
			return nil, err
		}
	}
	return f.Store.Standing(ctx)
}

// down fails every read.
func down([]int64) error { return errDown }

// TestAStoreIsKnownByWhatItStillHolds removes the last event read, and has
// the reads that tell a removal from another store fail.
//
//	tests: Recall.same, Recall.removed, Recall.probed
//	behaviour: a removal is no rebuild, and a failed probe is an error
//	ft:id=karl.recall.edges.anchor
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAnotherStore
//	added: 2026-12-23
func TestAStoreIsKnownByWhatItStillHolds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := emptied(t)
	p.put("fox 1", "fox 2", "fox 3", "fox 4", "fox 5", "fox 6")
	f := &faulty{Store: p.store}
	r := opened(t, f, indexPath(t))
	follow(t, r)
	f.get = down
	if err := r.Follow(ctx); !errors.Is(err, errDown) {
		t.Error("the anchor:", err)
	}
	// One that cannot be read is taken to be as it was.
	f.get = func([]int64) error { return store.ErrDamaged }
	follow(t, r)
	// The last read goes, and something is stored after it.
	p.drop(p.held["one"][4].Key, p.held["one"][5].Key)
	p.put("fox 7")
	reads := 0
	f.get = func([]int64) error {
		if reads++; reads > 1 {
			return errDown
		}
		return nil
	}
	if err := r.Follow(ctx); !errors.Is(err, errDown) {
		t.Error("a probe:", err)
	}
	f.get = nil
	had := r.current()
	follow(t, r)
	if r.current() != had {
		t.Error("read the store again for two events gone")
	}
	wants(t, r, "fox", "fox 1", "fox 2", "fox 3", "fox 4", "fox 7")
	// What is probed now includes some already gone.
	p.drop(p.held["one"][4].Key)
	p.put("fox 8")
	follow(t, r)
	if r.current() != had {
		t.Error("read the store again for one event gone")
	}
	// With nothing left of what was read, it is another store.
	p.replace("one", nil)
	p.in("two", "fox new")
	follow(t, r)
	wants(t, r, "fox", "fox new")
}

// TestWhatIsProbed picks the documents an index looks for.
//
//	tests: Recall.probed
//	behaviour: the newest in memory, then the ends of the newest segments
//	ft:id=karl.recall.edges.probed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestWhatIsProbed(t *testing.T) {
	t.Parallel()
	st := newState(0)
	for id := int64(40); id < 46; id++ {
		st.docs[id] = note{}
	}
	for _, first := range []int64{10, 20, 30} {
		st.pieces = append(st.pieces,
			&piece{first: first, last: first + 9})
	}
	want := []int64{45, 44, 43, 42, 39, 30, 29, 20}
	if got := (&Recall{}).probed(st); !slices.Equal(got, want) {
		t.Error(got)
	}
}

// TestSyncMeetsFailures has each read of who holds what fail, or find the
// store moved on, and then lets it through.
//
//	tests: Recall.sync, Recall.rehome, Recall.reap, state.bury
//	behaviour: a failed or overtaken sync is finished by a later follow
//	ft:id=karl.recall.edges.sync
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSyncFails
//	added: 2026-12-23
func TestSyncMeetsFailures(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := emptied(t)
	p.hold(base, turn("fox shared"), "one", "two")
	p.hold(base.Add(time.Hour), turn("fox both"), "one", "two")
	p.put("fox alone", "fox stays")
	p.in("bad", "fox unread", "fox lost")
	p.spoil("bad")
	f := &faulty{Store: p.store}
	r := opened(t, f, indexPath(t))
	fails := func(what string) {
		t.Helper()
		if err := r.Follow(ctx); !errors.Is(err, errDown) {
			t.Fatal(what, err)
		}
	}
	f.holdings = func() error { return errDown }
	fails("holdings")
	f.holdings = nil
	follow(t, r)
	// One session lets go what another still holds.
	p.replace("one", p.held["one"][2:])
	f.get = func(ids []int64) error {
		if len(ids) == 2 {
			return errDown
		}
		return nil
	}
	fails("who to count them in")
	f.get = func(ids []int64) error {
		if len(ids) == 2 {
			return store.ErrNotFound
		}
		return nil
	}
	follow(t, r)
	wants(t, r, "fox", "fox alone", "fox both", "fox shared", "fox stays")
	// Then no one holds what was alone. A session written as the holdings
	// are read may hold anything, so nothing is removed until a read
	// with none written.
	alone := func(i stream.Item) bool {
		return i.Event.GetTurn().GetTexts()[0] == "fox alone"
	}
	p.replace("one", slices.DeleteFunc(slices.Clone(p.held["one"]), alone))
	f.holdings = func() error {
		f.holdings = nil
		p.in("two", "fox meanwhile")
		return nil
	}
	follow(t, r)
	// One that could not be read goes too.
	p.replace("bad", p.held["bad"][1:])
	after := false
	f.holdings = func() error { after = true; return nil }
	f.standing = func() error {
		if after {
			return errDown
		}
		return nil
	}
	fails("what stands before removing")
	f.standing, f.holdings = nil, nil
	follow(t, r)
	got := find(t, r, "fox", 9)
	if strings.Contains(strings.Join(texts(got), " "), "alone") ||
		got.Damaged > 1 {
		t.Error("kept", texts(got), got.Damaged)
	}
}

// TestTheLaterWordOfWhereStands says twice where a session was at one
// place in it.
//
//	tests: paths.move, paths.where
//	behaviour: of two directories said of one place, the later stands
//	ft:id=karl.recall.edges.moved_twice
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestTheLaterWordOfWhereStands(t *testing.T) {
	t.Parallel()
	p := newPaths()
	p.move(1, 5, "/first", 1)
	p.move(1, 9, "/after", 2)
	p.move(1, 5, "/second", 3)
	for position, want := range map[int64]string{
		4: "", 6: "/second", 10: "/after",
	} {
		if got := p.where(caller{position: position}, 1); got != want {
			t.Errorf("at %d: %q", position, got)
		}
	}
}
