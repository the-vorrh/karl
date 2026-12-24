// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package segment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// manifest is where a test's manifest is.
const manifest = "manifest"

// stopping is a Syncer that stops the writer at its n-th sync, as the
// process ending there would: nothing after it is done.
func stopping(n int, steps *int) Syncer {
	return func(*os.File) error {
		*steps++
		if *steps == n {
			panic("stopped")
		}
		return nil
	}
}

// commit writes a segment of one document and a manifest naming it and
// those before.
func commit(dir string, n uint64, before Manifest, sync Syncer) error {
	w, err := Create(filepath.Join(dir, Name(n)), 0, sync)
	if err != nil {
		return err
	}
	w.Doc(int64(n), 1, nil)
	s, err := w.Finish()
	if err != nil {
		return err
	}
	s.Release()
	next := Manifest{Seq: n, State: []byte{byte(n)},
		Segments: append(slices.Clone(before.Segments), Name(n))}
	return Commit(filepath.Join(dir, manifest), next, sync)
}

// opened loads the manifest, sweeps and opens what it names, and says which
// documents there are.
func opened(t *testing.T, dir string) []int64 {
	t.Helper()
	m, err := Load(filepath.Join(dir, manifest))
	if err != nil {
		t.Fatal(err)
	}
	if err := Sweep(dir, m); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, name := range m.Segments {
		s, err := Open(context.Background(), filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID(0))
		s.Release()
	}
	if left, _ := os.ReadDir(dir); len(left) != len(m.Segments)+1 ||
		len(m.State) != 1 || m.State[0] != byte(m.Seq) {
		t.Fatalf("left %v, state %v of %d", left, m.State, m.Seq)
	}
	return ids
}

// stopAt commits a second segment, stopping at the n-th sync, and says
// whether it got that far.
func stopAt(t *testing.T, dir string, n int) (stopped bool) {
	t.Helper()
	before, err := Load(filepath.Join(dir, manifest))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { stopped = recover() != nil }()
	steps := 0
	if err := commit(dir, 2, before, stopping(n, &steps)); err != nil {
		t.Fatal(err)
	}
	return false
}

// TestStopAtEachStep stops at each sync of writing a segment and then the
// manifest, and opens what is left: the old index whole, or the new.
//
//	tests: Writer.Finish, Commit, Load, Sweep
//	behaviour: whenever the writer stops, a whole index is left
//	anti-test of: TestManifestSpoilt
//	ft:id=karl.segment.manifest.stopped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestStopAtEachStep(t *testing.T) {
	t.Parallel()
	// The syncs are the segment, its directory, the manifest and its
	// directory: before the third the manifest is the old one.
	wants := [][]int64{{1}, {1}, {1}, {1, 2}, {1, 2}}
	for n := 1; n <= len(wants); n++ {
		dir := t.TempDir()
		if err := commit(dir, 1, Manifest{}, unsynced); err != nil {
			t.Fatal(err)
		}
		if stopped := stopAt(t, dir, n); stopped != (n < len(wants)) {
			t.Fatalf("step %d: stopped %v", n, stopped)
		}
		if got := opened(t, dir); !slices.Equal(got, wants[n-1]) {
			t.Errorf("stopped at step %d: %v", n, got)
		}
	}
}

// TestManifestSpoilt loads manifests that are cut, changed, of another
// version or naming what is not a segment beside them.
//
//	tests: Load
//	behaviour: a manifest that is not whole is refused
//	anti-test of: TestStopAtEachStep
//	ft:id=karl.segment.manifest.spoilt
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestManifestSpoilt(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), manifest)
	if _, err := Load(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("loaded nothing:", err)
	}
	outside := Manifest{Segments: []string{"../x" + ext}}
	if err := Commit(path, outside, unsynced); err != nil {
		t.Fatal(err)
	}
	if m, err := Load(path); !errors.Is(err, ErrDamaged) {
		t.Fatal("named a file outside:", m, err)
	}
	if err := Commit(path, Manifest{Seq: 3}, unsynced); err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for n := range whole {
		changed := slices.Clone(whole)
		changed[n]++
		for _, b := range [][]byte{whole[:n], changed} {
			if err := os.WriteFile(path, b, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); !errors.Is(err, ErrDamaged) {
				t.Fatalf("byte %d: %v", n, err)
			}
		}
	}
}

// TestCommitRefused commits where it cannot, or with a disk that fails.
//
//	tests: Commit, Sweep
//	behaviour: a failed commit leaves no file behind
//	anti-test of: TestStopAtEachStep
//	ft:id=karl.segment.manifest.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCommitRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	full := errors.New("no room")
	fail := func(*os.File) error { return full }
	path := filepath.Join(dir, manifest)
	if err := Commit(path, Manifest{}, fail); !errors.Is(err, full) {
		t.Error(err)
	}
	if err := Commit(filepath.Join(dir, "no", "m"), Manifest{},
		unsynced); err == nil {
		t.Error("committed into no directory")
	}
	if err := commit(dir, 1, Manifest{}, fail); !errors.Is(err, full) {
		t.Error(err)
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Error("left", left)
	}
	if err := Sweep(path); err == nil {
		t.Error("swept no directory")
	}
}
