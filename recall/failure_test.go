// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/recall/recallmock"
	"github.com/the-vorrh/karl/store"
	"go.uber.org/mock/gomock"
)

// broken is a store whose read of one sort fails and whose others give one
// event.
func broken(t *testing.T, at string) *recallmock.MockStore {
	m := recallmock.NewMockStore(gomock.NewController(t))
	any := gomock.Any()
	down := func(here string) error {
		if here == at {
			return errDown
		}
		return nil
	}
	m.EXPECT().Get(any, any).AnyTimes().Return(nil, down("get"))
	m.EXPECT().Latest(any, any, any).AnyTimes().
		Return(nil, store.Tally{}, down("latest"))
	return m
}

// TestFindFails checks that a store failing under any read of a search is
// an error, not a short answer.
//
//	tests: Recall.Find, Recall.take, Recall.latest
//	behaviour: a failing store makes a search fail, never answer short
//	ft:id=karl.recall.failure.find_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestFindFails(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("newt")
	r := fresh(t, p)
	for at, query := range map[string]string{
		"get": "newt", "latest": "",
	} {
		r.store = broken(t, at)
		a, err := r.Find(context.Background(), query, everywhere, 5)
		if !errors.Is(err, errDown) || a.Found != nil {
			t.Errorf("%s: %v, %d lines", at, err, len(a.Found))
		}
	}
}

// TestRetryFails checks that a store failing while the next best of a
// group is read, after the best has gone, is an error too.
//
//	tests: Recall.read, Recall.readOne
//	behaviour: a failure after an event has gone is still an error
//	ft:id=karl.recall.failure.retry_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestRetryFails(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("newt")
	r := fresh(t, p)
	m := recallmock.NewMockStore(gomock.NewController(t))
	any := gomock.Any()
	gone := m.EXPECT().Get(any, any).Return(nil, store.ErrNotFound)
	m.EXPECT().Get(any, any).Return(nil, errDown).After(gone)
	r.store = m
	_, err := r.Find(context.Background(), "newt", everywhere, 5)
	if !errors.Is(err, errDown) {
		t.Error(err)
	}
}

// generations is a store whose generation can be read so many times.
func generations(t *testing.T, good int) *recallmock.MockStore {
	m := recallmock.NewMockStore(gomock.NewController(t))
	any := gomock.Any()
	ok := m.EXPECT().Generation(any).Times(good).Return(int64(1), nil)
	m.EXPECT().Generation(any).Return(int64(0), errDown).After(ok)
	m.EXPECT().After(any, any, any, any).AnyTimes().Return(nil, nil)
	m.EXPECT().Standing(any).AnyTimes().Return(nil, nil)
	return m
}

// TestFollowFails checks the failures that stop an index catching up: the
// store's generation, the lock, and a save part way.
//
//	tests: Recall.Follow, Recall.pass, Recall.catchUp
//	behaviour: a follow that cannot finish says why
//	ft:id=karl.recall.failure.follow_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestFollowFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for good := range 2 {
		r := opened(t, generations(t, good), indexPath(t))
		if err := r.Follow(ctx); !errors.Is(err, errDown) {
			t.Errorf("generation %d: %v", good, err)
		}
	}
	at := indexPath(t)
	if err := os.Mkdir(at+".lock", 0o700); err != nil {
		t.Fatal(err)
	}
	// Without the lock the store is never asked.
	none := recallmock.NewMockStore(gomock.NewController(t))
	if err := opened(t, none, at).Follow(ctx); err == nil {
		t.Error("followed without a lock")
	}
}

// refusing is a Syncer that will not.
func refusing(*os.File) error { return errDown }

// TestSaveFailsPartWay checks that a segment that cannot be written during
// a long build is reported, and leaves nothing half made.
//
//	tests: Recall.catchUp, Recall.flush
//	behaviour: a write that fails during a build stops it and says so
//	ft:id=karl.recall.failure.save_fails_part_way
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestSaveFailsPartWay(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("newt", "newt", "newt")
	at := indexPath(t)
	r := opened(t, p.store, at)
	r.flushBytes, r.syncer = 1, refusing
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
	if left := inFolder(t, at); len(left) > 0 {
		t.Fatal("left", left)
	}
}

// inFolder are the names in the folder of an index.
func inFolder(t testing.TB, at string) []string {
	t.Helper()
	entries, err := os.ReadDir(at)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// TestOpenRefused checks the two things that stop an index being opened.
//
//	tests: Open
//	behaviour: does not open when cancelled or with nowhere to keep a file
//	ft:id=karl.recall.failure.open_refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestOpenRefused(t *testing.T) {
	t.Parallel()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Open(cancelled, nil, indexPath(t)); err == nil {
		t.Error("opened when cancelled")
	}
	file := indexPath(t)
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	under := filepath.Join(file, "index")
	if _, err := Open(context.Background(), nil, under); err == nil {
		t.Error("opened under a file")
	}
}

// indexPath is a fresh name for an index.
func indexPath(t testing.TB) string {
	return filepath.Join(t.TempDir(), "index")
}

// TestForeign checks that something not karl's where the index goes stops
// it opening, is named, and is left as it was.
//
//	tests: Open
//	behaviour: what is not karl's index is refused and left alone
//	anti-test of: TestOldIndex
//	ft:id=karl.recall.failure.foreign
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestForeign(t *testing.T) {
	t.Parallel()
	for _, mine := range []string{"", "my notes, not yours"} {
		at := indexPath(t)
		if err := os.WriteFile(at, []byte(mine), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Open(context.Background(), nil, at)
		if !errors.Is(err, errForeign) ||
			!strings.Contains(err.Error(), at) {
			t.Errorf("%q: %v", mine, err)
		}
		if now, err := os.ReadFile(at); err != nil ||
			string(now) != mine {
			t.Error("changed:", string(now), err)
		}
	}
}

// TestOldIndex checks that an index of one file, as karl kept it before, is
// taken away with what its writers left, and built again.
//
//	tests: Open, Follow
//	behaviour: an old index file is removed and built again
//	anti-test of: TestForeign
//	ft:id=karl.recall.failure.old_index
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestOldIndex(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("vole")
	at := indexPath(t)
	beside := []string{at, at + ".build", at + ".tmp-12", at + ".notes"}
	for _, name := range beside {
		if err := os.WriteFile(name, []byte("KRCL\x07old"),
			0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := opened(t, p.store, at)
	follow(t, r)
	wants(t, r, "vole", "vole")
	for i, name := range beside[1:] {
		_, err := os.Stat(name)
		if gone := os.IsNotExist(err); gone != (i < 2) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
