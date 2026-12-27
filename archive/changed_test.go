// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package archive

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/stream"
)

// failed ranges over a source and gives how many items came first and the
// error that ended it.
func failed(t *testing.T, s stream.Source) (int, error) {
	t.Helper()
	n := 0
	for _, err := range s.Items {
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// TestAFileThatChangesIsRefused lists a conversation and then changes a
// file of it in each way, before its items are read.
//
//	tests: ReadAll
//	behaviour: fails a source whose file is not as listed, and names it
//	anti-test of: TestItemsAreReadAgain
//	ft:id=karl.archive.changed.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAFileThatChangesIsRefused(t *testing.T) {
	t.Parallel()
	one := imported("made", said{"OPERATOR", "first"})
	for how, now := range map[string]string{
		"rewritten": imported("made", said{"OPERATOR", "other"}),
		"longer":    one + "more\n",
		"broken":    "junk\n",
		"live":      live,
		"gone":      "",
	} {
		dir := put(t, t.TempDir(), "01-window.md", one)
		sources, _ := all(dir)
		path := filepath.Join(dir, "01-window.md")
		if now == "" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else {
			put(t, dir, "01-window.md", now)
		}
		n, err := failed(t, sources[0])
		named := err != nil && strings.Contains(err.Error(), path)
		if !named || n != 1 {
			t.Errorf("%s: %d items, then %v", how, n, err)
		}
	}
}

// TestItemsAreReadAgain ranges twice over a source whose files stand, and
// stops part way.
//
//	tests: ReadAll
//	behaviour: gives the same items each time the files are as listed
//	ft:id=karl.archive.changed.again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestItemsAreReadAgain(t *testing.T) {
	t.Parallel()
	dir := put(t, t.TempDir(), "01-window.md", imported("made",
		said{"OPERATOR", "first"}, said{"assistant", "second"}))
	sources, _ := all(dir)
	was, is := items(t, sources[0]), items(t, sources[0])
	if len(was) != 3 || len(is) != 3 || !same(was[2], is[2]) {
		t.Fatalf("%d then %d items", len(was), len(is))
	}
	for stop := range 3 {
		n := 0
		for range sources[0].Items {
			if n == stop {
				break
			}
			n++
		}
		if n != stop {
			t.Errorf("stopped after %d, not %d", n, stop)
		}
	}
}

// TestAFileSpoiledPartWayIsRefused spoils the second file of a conversation
// once the first turn has been given, when the turns have been found.
//
//	tests: ReadAll
//	behaviour: fails a source whose file is spoiled while its items are read
//	anti-test of: TestAFileThatChangesIsRefused
//	ft:id=karl.archive.changed.part_way
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestAFileSpoiledPartWayIsRefused(t *testing.T) {
	t.Parallel()
	one := imported("made", said{"OPERATOR", "first"})
	two := imported("made", said{"assistant", "second"})
	for how, spoil := range map[string]func(path string) error{
		"removed": os.Remove,
		"a directory": func(path string) error {
			return errors.Join(os.Remove(path), os.Mkdir(path, 0o700))
		},
		"rewritten": func(path string) error {
			return os.WriteFile(path,
				[]byte(strings.Replace(two, "second", "SECOND", 1)), 0o600)
		},
	} {
		dir := put(t, t.TempDir(), "01-window.md", one,
			"02-window.md", two)
		sources, _ := all(dir)
		path := filepath.Join(dir, "02-window.md")
		var failed error
		n := 0
		for item, err := range sources[0].Items {
			if failed = err; err == nil && item.Event.HasTurn() && n == 0 {
				n++
				if err := spoil(path); err != nil {
					t.Fatal(err)
				}
			}
		}
		if failed == nil || !strings.Contains(failed.Error(), path) {
			t.Errorf("%s: got %v", how, failed)
		}
	}
}
