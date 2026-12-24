// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package segment

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"pgregory.net/rapid"
)

// unsynced leaves a file to the system, which a test may.
func unsynced(*os.File) error { return nil }

// given are what a segment is written from.
type given struct {
	ids    []int64
	words  map[string]map[string]string
	fields map[int64]byte
}

// drawn is a random segment's worth.
func drawn(t *rapid.T) given {
	g := given{words: map[string]map[string]string{},
		fields: map[int64]byte{}}
	ids := rapid.SliceOfDistinct(rapid.Int64Range(-5, 500),
		func(id int64) int64 { return id }).Draw(t, "ids")
	slices.Sort(ids)
	g.ids = ids
	for _, id := range ids {
		g.fields[id] = rapid.Byte().Draw(t, "field")
	}
	key := rapid.StringMatching("[abc]{0,7}")
	for _, name := range []string{"one", "two"} {
		g.words[name] = rapid.MapOfN(key, rapid.StringN(0, 9, -1),
			0, 200).Draw(t, name)
	}
	return g
}

// written writes what is given and opens it.
func written(t *rapid.T, path string, g given) *Segment {
	w, err := Create(path, 1, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range g.ids {
		w.Doc(id, uint32(id), []byte{g.fields[id]})
	}
	for _, name := range []string{"one", "two"} {
		w.Dict(name)
		var keys []string
		for k := range g.words[name] {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			w.Add([]byte(k), []byte(g.words[name][k]))
		}
	}
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// same checks that a segment holds what was given.
func same(t *rapid.T, s *Segment, g given) {
	if s.Len() != len(g.ids) {
		t.Fatalf("%d documents of %d", s.Len(), len(g.ids))
	}
	for i, id := range g.ids {
		got, words, field := s.Doc(i)
		if got != id || words != uint32(id) || field[0] != g.fields[id] {
			t.Fatalf("doc %d: %d %d %v", i, got, words, field)
		}
	}
	for name, words := range g.words {
		held := map[string]string{}
		for e := s.Dict(name).All(); e.Next(); {
			held[string(e.Key)] = string(e.Value)
		}
		if len(held) != len(words) {
			t.Fatalf("%s: %d keys of %d", name, len(held), len(words))
		}
		for k, v := range words {
			got, ok := s.Dict(name).Get(k)
			if !ok || string(got) != v || held[k] != v {
				t.Fatalf("%s %q: %q %v", name, k, got, ok)
			}
		}
	}
}

// TestWrittenIsRead writes random documents and dictionaries and reads
// them back, from the writer's segment and from one opened afresh.
//
//	tests: Writer, Open, Dict.Get, Dict.All
//	behaviour: what is written is what is read, with its checksum
//	anti-test of: TestDisorder
//	ft:id=karl.segment.write.round-trip
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestWrittenIsRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		g := drawn(t)
		path := filepath.Join(dir, "s")
		s := written(t, path, g)
		defer s.Release()
		same(t, s, g)
		again, err := Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		defer again.Release()
		same(t, again, g)
		if again.Path() != path || again.Size() != s.Size() ||
			!slices.Equal(again.Dicts(), []string{"one", "two"}) {
			t.Fatal(again.Path(), again.Size(), again.Dicts())
		}
	})
}

// misuse are the ways of writing out of order.
var misuse = map[string]func(*Writer){
	"ids falling": func(w *Writer) {
		w.Doc(2, 0, nil)
		w.Doc(2, 0, nil)
	},
	"fields of another width": func(w *Writer) {
		w.Doc(1, 0, []byte{1})
	},
	"a document after a dictionary": func(w *Writer) {
		w.Dict("one")
		w.Doc(1, 0, nil)
	},
	"an entry with no dictionary": func(w *Writer) {
		w.Add([]byte("a"), nil)
	},
	"keys falling": func(w *Writer) {
		w.Dict("one")
		w.Add([]byte("b"), nil)
		w.Add([]byte("a"), nil)
	},
}

// TestDisorder writes out of order, which leaves no file.
//
//	tests: Writer.Finish, Writer.Abort
//	behaviour: a segment written out of order is not made
//	anti-test of: TestWrittenIsRead
//	ft:id=karl.segment.write.disorder
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestDisorder(t *testing.T) {
	t.Parallel()
	for name, wrongly := range misuse {
		dir := t.TempDir()
		w, err := Create(filepath.Join(dir, "s"), 0, Sync)
		if err != nil {
			t.Fatal(err)
		}
		wrongly(w)
		if s, err := w.Finish(); !errors.Is(err, errOrder) {
			t.Errorf("%s: %v %v", name, s, err)
		}
		if left, _ := os.ReadDir(dir); len(left) > 0 {
			t.Errorf("%s left %v", name, left)
		}
	}
}

// TestGivenUp gives up a segment, and begins one where none can be.
//
//	tests: Writer.Abort, Create, Rename
//	behaviour: a segment given up, or with nowhere to go, leaves nothing
//	anti-test of: TestWrittenIsRead
//	ft:id=karl.segment.write.given-up
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestGivenUp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	w, err := Create(filepath.Join(dir, "s"), 0, Sync)
	if err != nil {
		t.Fatal(err)
	}
	w.Dict("one")
	w.Add(binary.AppendUvarint(nil, 1), nil)
	if err := w.Abort(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Fatalf("left %v", left)
	}
	if _, err := Create(filepath.Join(dir, "no", "s"), 0, Sync); err == nil {
		t.Error("began a segment in no directory")
	}
	if err := Rename(filepath.Join(dir, "s"), dir, Sync); err == nil {
		t.Error("renamed a file that is not there")
	}
	// A directory that may be written and not read cannot be synced.
	shut := filepath.Join(dir, "shut")
	err = os.Mkdir(shut, 0o700)
	if err == nil {
		err = os.WriteFile(filepath.Join(shut, "a"), nil, 0o600)
	}
	if err == nil {
		err = os.Chmod(shut, 0o300)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
	err = Rename(filepath.Join(shut, "a"), filepath.Join(shut, "b"), Sync)
	if !errors.Is(err, os.ErrPermission) {
		t.Error("synced a directory that cannot be read:", err)
	}
}

// TestFieldsTooWide begins segments whose documents' fields have no width
// the head can say.
//
//	tests: Create
//	behaviour: a width that cannot be written is refused, with no file
//	anti-test of: TestWrittenIsRead
//	ft:id=karl.segment.write.wide
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestFieldsTooWide(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, width := range []int{-1, 1 << 16} {
		w, err := Create(filepath.Join(dir, "s"), width, unsynced)
		if err == nil || w != nil {
			t.Error("began a segment of width", width)
		}
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Error("left", left, err)
	}
}
