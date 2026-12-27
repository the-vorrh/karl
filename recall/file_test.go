// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/stream"
)

// errDown is a made up failure of the store.
var errDown = errors.New("made up failure")

// TestReopen checks that a saved index is loaded with its moments, and only
// what is new is read.
//
//	tests: Open, Follow
//	behaviour: loads a saved index and reads only what is new
//	ft:id=karl.recall.file.reopen
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestReopen(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("owl one")
	path := filepath.Join(t.TempDir(), "deeper", "index")
	follow(t, opened(t, p.store, path))
	r := opened(t, p.store, path)
	before := find(t, r, "owl", 1).Found[0]
	if before.Session != "one" || before.First.IsZero() {
		t.Fatalf("got %+v", before)
	}
	saved := r.current().last
	p.put("owl two")
	var asked []int64
	h := hooks{after: func(id int64, _ []stream.Kind) error {
		asked = append(asked, id)
		return nil
	}}
	r = opened(t, h.over(t, p.store), path)
	follow(t, r)
	wants(t, r, "owl", "owl one", "owl two")
	if asked[0] != saved {
		t.Fatalf("asked after %v, saved to %d", asked, saved)
	}
}

// TestFilesArePrivate checks that only the owner can read what is written.
//
//	tests: Follow
//	behaviour: writes files only their owner can read
//	ft:id=karl.recall.file.files_are_private
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestFilesArePrivate(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox")
	path := filepath.Join(t.TempDir(), "index")
	follow(t, opened(t, p.store, path))
	all := []string{path, path + ".lock"}
	for _, name := range inFolder(t, path) {
		all = append(all, filepath.Join(path, name))
	}
	if len(all) != 4 {
		t.Fatal("wrote", all)
	}
	for _, name := range all {
		info, err := os.Stat(name)
		if err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Fatal(info, err)
		}
	}
}

// spoil changes every file of an index in one of the ways a disk might.
func spoil(t *testing.T, at, how string) {
	t.Helper()
	for _, name := range inFolder(t, at) {
		path := filepath.Join(at, name)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(name, ".kseg") != (how != "manifest") {
			continue
		}
		switch how {
		case "cut":
			b = b[:len(b)/2]
		case "missing":
			err = os.Remove(path)
		default:
			b[len(b)/2] ^= 0xff
		}
		if how != "missing" {
			err = os.WriteFile(path, b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestDamaged spoils the segments or the manifest, and follows again. A
// segment's ids alone are read again, and a manifest's loss rebuilds all.
//
//	tests: Open, Follow, Recall.repair
//	behaviour: a spoilt index is made good from the store
//	ft:id=karl.recall.file.damaged
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestDamaged(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox one", "fox two")
	for _, how := range []string{"cut", "flipped", "missing", "manifest"} {
		at := indexPath(t)
		follow(t, opened(t, p.store, at))
		spoil(t, at, how)
		var asked []int64
		h := hooks{after: func(id int64, _ []stream.Kind) error {
			asked = append(asked, id)
			return nil
		}}
		r := opened(t, h.over(t, p.store), at)
		follow(t, r)
		wants(t, r, "fox", "fox one", "fox two")
		if asked[0] != 0 || len(r.current().holes) != 0 {
			t.Error(how, asked, r.current().holes)
		}
	}
}

// TestHalfWritten checks a writer that died before naming what it wrote:
// the old index holds, and what was left is cleared away.
//
//	tests: Follow
//	behaviour: keeps the old index and sweeps a half-written file
//	ft:id=karl.recall.file.half_written
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestSaveFails
//	added: 2026-12-22
func TestHalfWritten(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("bat one")
	path := filepath.Join(t.TempDir(), "[a", "index")
	follow(t, opened(t, p.store, path))
	left := []string{"00000000000000ff.kseg",
		"0000000000000100.kseg.tmp", manifestName + ".tmp"}
	for _, name := range left {
		err := os.WriteFile(filepath.Join(path, name), []byte("KSEG"),
			0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := opened(t, p.store, path)
	wants(t, r, "bat", "bat one")
	follow(t, r)
	wants(t, r, "bat", "bat one")
	if now := inFolder(t, path); len(now) != 2 {
		t.Fatal("left behind", now)
	}
}

// TestSaveFails checks that a failed write is reported and leaves nothing
// half made.
//
//	tests: Follow
//	behaviour: reports a failed write and leaves no temporary file
//	anti-test of: TestReopen
//	ft:id=karl.recall.file.save_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestSaveFails(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("cow")
	path := filepath.Join(t.TempDir(), "index")
	r := opened(t, p.store, path)
	r.syncer = refusing
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
	if left := inFolder(t, path); len(left) != 0 {
		t.Fatal(left)
	}
}

// long is a past of several batches.
func long(t *testing.T) *past {
	p := emptied(t)
	words := make([]string, 3*batchSize)
	for i := range words {
		words[i] = "hen"
	}
	p.put(words...)
	return p
}

// often opens an index that writes during a build after every batch.
func often(t *testing.T, s Store, path string) *Recall {
	r := opened(t, s, path)
	r.flushBytes = 1
	return r
}

// failAt makes the store fail once reading gets to id.
func failAt(id int64) hooks {
	return hooks{after: func(after int64, _ []stream.Kind) error {
		if after >= id {
			return errDown
		}
		return nil
	}}
}

// onDisk is how far the manifest of an index says it has read.
func onDisk(t testing.TB, path string) (generation, last int64) {
	t.Helper()
	m, err := segment.Load(filepath.Join(path, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	st, _, err := decode(m.State, len(m.Segments))
	if err != nil {
		t.Fatal(err)
	}
	return st.generation, st.last
}

// rekeyed renumbers the sessions of a past, as a store made again would, so
// that what was read of it is read again.
func rekeyed(p *past) {
	pgtest.Execute(p.t, p.url, "UPDATE sessions SET key = key || '!'")
}

// TestInterruptedBuild checks that a long first build keeps its progress.
//
//	tests: Follow
//	behaviour: keeps the progress of a long build that fails
//	ft:id=karl.recall.file.interrupted_build
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestFollowFails
//	added: 2026-12-22
func TestInterruptedBuild(t *testing.T) {
	t.Parallel()
	p := long(t)
	path := filepath.Join(t.TempDir(), "index")
	r := often(t, failAt(2*batchSize).over(t, p.store), path)
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
	if _, last := onDisk(t, path); last != 2*batchSize {
		t.Fatal(last)
	}
}

// TestInterruptedRebuild checks that a rebuild cut short leaves the old
// index whole, and is taken up where it stopped.
//
//	tests: Follow, Recall.resumed
//	behaviour: leaves the old index whole and resumes the rebuild
//	ft:id=karl.recall.file.interrupted_rebuild
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestFollowFails
//	added: 2026-12-22
func TestInterruptedRebuild(t *testing.T) {
	t.Parallel()
	p := long(t)
	path := filepath.Join(t.TempDir(), "index")
	follow(t, often(t, p.store, path))
	rekeyed(p)
	r := often(t, failAt(batchSize).over(t, p.store), path)
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
	if _, last := onDisk(t, path); last != 3*batchSize {
		t.Fatal("old index changed", last)
	}
	var first []int64
	h := hooks{after: func(id int64, _ []stream.Kind) error {
		first = append(first, id)
		return nil
	}}
	again := opened(t, h.over(t, p.store), path)
	follow(t, again)
	// The first read after the anchor is the rebuild taken up.
	if a := find(t, again, "hen", 1); a.Total != 3*batchSize ||
		slices.Contains(first, 0) {
		t.Fatal(a.Total, first)
	}
	if left := inFolder(t, path); slices.Contains(left, buildName) {
		t.Fatal("left", left)
	}
}

// TestReplaceDuringFollow removes an event while it is being read past, and
// checks that it is taken out of the index.
//
//	tests: Follow, Recall.reap
//	behaviour: what goes while it is reading is taken out
//	ft:id=karl.recall.file.replace_during_follow
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestReplaceDuringFollow(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("ram old", "ram stays")
	path := filepath.Join(t.TempDir(), "index")
	done := false
	h := hooks{after: func(id int64, _ []stream.Kind) error {
		if id > 0 && !done {
			done = true
			p.drop("e1")
			p.put("ram new")
		}
		return nil
	}}
	r := opened(t, h.over(t, p.store), path)
	follow(t, r)
	wants(t, r, "ram", "ram new", "ram stays")
	g := r.current().generation
	if g != p.generation() || r.current().live() != 2 {
		t.Fatal(g, r.current().live())
	}
}

// TestEndlessReplace checks that a store that never settles does not hold
// Follow for ever, and is not taken for current.
//
//	tests: Follow
//	behaviour: gives up on a store that never settles
//	anti-test of: TestReplaceDuringFollow
//	ft:id=karl.recall.file.endless_replace
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestEndlessReplace(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("pig")
	h := hooks{after: func(id int64, _ []stream.Kind) error {
		if id > 0 {
			p.in("churn", "gone at once")
			p.drop(p.held["churn"][0].Key)
		}
		return nil
	}}
	r := opened(t, h.over(t, p.store),
		filepath.Join(t.TempDir(), "index"))
	follow(t, r)
	wants(t, r, "pig", "pig")
	if r.current().generation == p.generation() {
		t.Fatal("taken for current")
	}
}

// TestSearchDuringRebuild checks that the old index answers while a new one
// is being built.
//
//	tests: Find, Follow
//	behaviour: answers from the old index while a new one is built
//	ft:id=karl.recall.file.search_during_rebuild
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestRealAfterReplace
//	added: 2026-12-22
func TestSearchDuringRebuild(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("elk one", "elk two")
	path := filepath.Join(t.TempDir(), "index")
	follow(t, opened(t, p.store, path))
	rekeyed(p)
	var r *Recall
	h := hooks{after: func(id int64, _ []stream.Kind) error {
		if id > 0 {
			return nil
		}
		a := find(t, r, "elk", 5)
		if a.Total != 2 || r.current().live() != 2 {
			t.Error("old index gone:", a.Total)
		}
		return errDown
	}}
	r = opened(t, h.over(t, p.store), path)
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
}

// TestFindWhileFollowing searches while the index is being filled, for the
// race detector, and wants everything once it is full.
//
//	tests: Find, Follow
//	behaviour: searches safely during a follow and ends with everything
//	ft:id=karl.recall.file.find_while_following
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestFindWhileFollowing(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	words := make([]string, 4*batchSize)
	for i := range words {
		words[i] = "koi"
	}
	p.put(words...)
	r := opened(t, p.store, filepath.Join(t.TempDir(), "index"))
	var waiting sync.WaitGroup
	waiting.Go(func() { follow(t, r) })
	for range 20 {
		find(t, r, "koi", 3)
	}
	waiting.Wait()
	if a := find(t, r, "koi", 3); a.Total != 4*batchSize {
		t.Fatal(a.Total)
	}
}

// holder is set in a child process, to the lock it is to hold.
const holder = "RECALL_TEST_HOLD"

// TestHoldLock does nothing unless it is the child of TestTwoProcesses, in
// which it holds the lock until its input closes.
//
//	tests: lock
//	behaviour: holds the lock for another test's child process
//	ft:id=karl.recall.file.hold_lock
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;subprocess
//	ft:objective=none
//	ft:no-antitest=TestTwoProcesses
//	added: 2026-12-22
func TestHoldLock(t *testing.T) {
	path := os.Getenv(holder)
	if path == "" {
		t.Skip("only as a child")
	}
	release, held, err := lock(path)
	if err != nil || !held {
		t.Fatal(held, err)
	}
	defer release()
	_, _ = os.Stdout.WriteString("held\n")
	_, _ = bufio.NewReader(os.Stdin).ReadString(0)
}

// child starts a process holding the lock, and returns what ends it.
func child(t *testing.T, path string) func() {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHoldLock$")
	cmd.Env = append(os.Environ(), holder+"="+path)
	in, err := cmd.StdinPipe()
	out, outErr := cmd.StdoutPipe()
	if err := errors.Join(err, outErr, cmd.Start()); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if line != "held\n" {
		t.Fatal(line, err)
	}
	return func() {
		if err := errors.Join(in.Close(), cmd.Wait()); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTwoProcesses checks that without the lock an index reads what was
// saved and catches up, but writes nothing.
//
//	tests: Follow, lock
//	behaviour: reads and catches up but writes nothing without the lock
//	ft:id=karl.recall.file.two_processes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files;subprocess
//	ft:objective=none
//	ft:no-antitest=TestFollowFails
//	added: 2026-12-22
func TestTwoProcesses(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("asp one")
	path := filepath.Join(t.TempDir(), "index")
	follow(t, opened(t, p.store, path))
	end := child(t, path+".lock")
	p.put("asp two")
	r := opened(t, p.store, path)
	follow(t, r)
	wants(t, r, "asp", "asp one", "asp two")
	if _, last := onDisk(t, path); last != 1 {
		t.Fatal("written without the lock", last)
	}
	end()
	follow(t, r)
	if _, last := onDisk(t, path); last != 2 {
		t.Fatal(last)
	}
}

// TestLockLetGo lets a lock go while a copy of its file is open, as one is
// in a program that is only just being started.
//
//	tests: letGo
//	behaviour: the lock can be had again at once, whoever has a copy
//	anti-test of: TestTwoProcesses
//	ft:id=karl.recall.file.lock_let_go
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-27
func TestLockLetGo(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "lock")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	fd := int(f.Fd())
	if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	other, err := syscall.Dup(fd)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Close(other) }()
	letGo(f)
	release, held, err := lock(path)
	if err != nil || !held {
		t.Fatal("still locked", held, err)
	}
	release()
}

// rereadBy is whether a search, the latest, one speaker's latest and a path
// each say that the index is being read again.
func rereadBy(t *testing.T, r *Recall) []bool {
	t.Helper()
	ctx := context.Background()
	var all []bool
	for query, span := range map[string]stream.Span{
		"fox": {}, "": {}, " ": {Said: []stream.Speaker{stream.Unknown}},
	} {
		a, err := r.Find(ctx, query, span, 3)
		if err != nil {
			t.Fatal(query, err)
		}
		all = append(all, a.Rereading)
	}
	n, err := r.Naming(ctx, Asked{Path: "a.go"}, stream.Span{}, 3)
	if err != nil {
		t.Fatal(err)
	}
	return append(all, n.Rereading, r.Rereading())
}

// TestSaysRereading opens an index with a segment spoilt. Until a follow
// has read its events again, every answer says so, and no longer after.
//
//	tests: Recall.Rereading, Recall.Find, Recall.Naming
//	behaviour: an answer short of a segment says that it may be
//	anti-test of: TestDamaged
//	ft:id=karl.recall.file.says_rereading
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestSaysRereading(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox one", "fox two")
	at := indexPath(t)
	follow(t, opened(t, p.store, at))
	whole := []bool{false, false, false, false, false}
	if got := rereadBy(t, opened(t, p.store, at)); !slices.Equal(got, whole) {
		t.Fatal("a sound index says:", got)
	}
	spoil(t, at, "cut")
	r := opened(t, p.store, at)
	short := []bool{true, true, true, true, true}
	if got := rereadBy(t, r); !slices.Equal(got, short) {
		t.Error("with a segment spoilt:", got)
	}
	follow(t, r)
	if got := rereadBy(t, r); !slices.Equal(got, whole) {
		t.Error("after it was read again:", got)
	}
}
