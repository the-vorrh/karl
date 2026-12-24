// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package segment

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"pgregory.net/rapid"
)

// lined is a segment of the ids from first, count of them, each with its
// low byte as its field and an entry under its own key.
func lined(t *testing.T, dir string, first, count int) *Segment {
	t.Helper()
	path := filepath.Join(dir, Name(uint64(first)))
	w, err := Create(path, 1, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	for id := first; id < first+count; id++ {
		w.Doc(int64(id), 1, []byte{byte(id)})
	}
	w.Dict("ids")
	for id := first; id < first+count; id++ {
		w.Add(keyOf(id), []byte{byte(id)})
	}
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Release)
	return s
}

// keyOf is the key of an id, in the order of ids.
func keyOf(id int) []byte { return order16(uint16(id)) }

// order16 writes a number so that keys sort as numbers do.
func order16(v uint16) []byte { return []byte{byte(v >> 8), byte(v)} }

// firsts keeps the first value held under a key.
var firsts = map[string]Join{"ids": func(dst []byte, held []Held) []byte {
	return append(dst, held[0].Value...)
}}

// TestMergeKeeps merges segments, leaving some documents out and changing
// the fields of others.
//
//	tests: Merge, Numbers.Of
//	behaviour: what is kept is whole and in order, and numbered anew
//	anti-test of: TestMergeStopped
//	ft:id=karl.segment.merge.keeps
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestMergeKeeps(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := lined(t, dir, 0, 300), lined(t, dir, 300, 300)
	var numbers []Numbers
	join := func(dst []byte, held []Held) []byte {
		numbers = append(numbers, held[0].Numbers)
		return append(dst, held[0].Value...)
	}
	odd := func(n int) bool { return n%2 == 1 }
	turned := func(n int, has []byte) []byte { return []byte{^has[0]} }
	s, err := Merge(filepath.Join(dir, "m"), Merging{
		Sources: []Source{{Seg: a, Dead: odd},
			{Seg: b, Fields: turned}},
		Joins: map[string]Join{"ids": join},
	}, unsynced)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	if s.Len() != 450 || s.ID(149) != 298 || s.ID(150) != 300 {
		t.Fatal(s.Len(), s.ID(149), s.ID(150))
	}
	if _, _, field := s.Doc(150); field[0] != ^byte(300%256) {
		t.Error("the field was not changed:", field)
	}
	// The first source has lost every other document, and the second
	// none.
	first, of := numbers[0], numbers[len(numbers)-1]
	if of.Base != 150 || of.Each != nil || of.Of(7) != 157 {
		t.Error("the second source is numbered", of.Base, of.Of(7))
	}
	if first.Of(8) != 4 || first.Of(9) != Gone {
		t.Error("the first is numbered", first.Of(8), first.Of(9))
	}
	err = Guard(func() error { first.Of(300); return nil })
	if !errors.Is(err, ErrDamaged) {
		t.Error("numbered a document it has not:", err)
	}
	if v, ok := s.Dict("ids").Get(string(keyOf(599))); !ok || v[0] != 87 {
		t.Error(v, ok)
	}
}

// TestMergeNothing merges segments all of whose documents are dead.
//
//	tests: Merge
//	behaviour: no segment is made of nothing
//	anti-test of: TestMergeKeeps
//	ft:id=karl.segment.merge.nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestMergeNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	all := func(int) bool { return true }
	s, err := Merge(filepath.Join(dir, "m"), Merging{
		Sources: []Source{{Seg: lined(t, dir, 0, 3), Dead: all}},
	}, unsynced)
	if s != nil || err != nil {
		t.Fatal(s, err)
	}
}

// TestMergeStopped ends merges part way: by the pause, at the first and
// the last of its calls, and by a dictionary with no join.
//
//	tests: Merge
//	behaviour: a merge that is ended leaves no file
//	anti-test of: TestMergeKeeps
//	ft:id=karl.segment.merge.stopped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestMergeStopped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sources := []Source{{Seg: lined(t, dir, 0, 3*pauseEvery)}}
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	stopped := errors.New("stopping")
	path := filepath.Join(dir, "m")
	for at := 1; at < 6; at++ {
		calls := 0
		s, err := Merge(path, Merging{Sources: sources, Joins: firsts,
			Pause: func() error {
				if calls++; calls == at {
					return stopped
				}
				return nil
			}}, unsynced)
		if s != nil || !errors.Is(err, stopped) {
			t.Fatal(at, s, err)
		}
	}
	if _, err := Merge(path, Merging{Sources: sources},
		unsynced); !errors.Is(err, ErrDamaged) {
		t.Fatal(err)
	}
	if after, _ := os.ReadDir(dir); len(after) != len(before) {
		t.Fatal("left", after)
	}
	if _, err := Merge(filepath.Join(dir, "no", "m"), Merging{
		Sources: sources, Joins: firsts,
	}, unsynced); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("merged into no directory:", err)
	}
}

// filled flushes segments of the sizes drawn and merges as the policy says
// until it has nothing more, and gives the sizes left and how much was
// written again.
func filled(t *rapid.T, p Policy) (sizes []int64, again, total int64) {
	flushes := rapid.SliceOfN(rapid.Int64Range(p.Unit/2, p.Unit-1),
		1, 300).Draw(t, "flushes")
	for _, size := range flushes {
		sizes, total = append(sizes, size), total+size
		for {
			from, to, ok := p.Plan(sizes)
			if !ok {
				break
			}
			made := int64(0)
			for _, s := range sizes[from:to] {
				made += s
			}
			if made > p.Cap || to-from < 2 {
				t.Fatalf("merge %v of cap %d", sizes[from:to], p.Cap)
			}
			again += made
			sizes = slices.Replace(sizes, from, to, made)
		}
	}
	return sizes, again, total
}

// TestPlanBounds merges as the policy says over random flushes: there are
// never more segments than the fan allows in each class beside those at the
// cap, nothing over the cap is made, and each byte is written again no
// more than once a class.
//
//	tests: Policy.Plan
//	behaviour: segments stay few and rewriting stays in proportion
//	anti-test of: TestPlanNone
//	ft:id=karl.segment.merge.plan
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestPlanBounds(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		p := Policy{Fan: rapid.IntRange(2, 8).Draw(t, "fan"),
			Unit: 100}
		p.Cap = p.Unit * rapid.Int64Range(2, 200).Draw(t, "cap")
		sizes, again, total := filled(t, p)
		classes := p.class(p.Cap) + 1
		// Those too big to be paired under the cap are full.
		full := int(2*total/p.Cap) + 1
		if len(sizes) > p.Fan*classes+full {
			t.Fatalf("%d segments of %v", len(sizes), p)
		}
		if again > int64(classes+2)*total {
			t.Fatalf("%d written again of %d", again, total)
		}
	})
}

// TestPlanNone plans where there is nothing to merge.
//
//	tests: Policy.Plan
//	behaviour: fewer than the fan, or all too big, are left
//	anti-test of: TestPlanBounds
//	ft:id=karl.segment.merge.none
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestPlanNone(t *testing.T) {
	t.Parallel()
	p := Policy{Fan: 3, Unit: 10, Cap: 100}
	for _, sizes := range [][]int64{
		nil, {5, 5}, {80, 80, 80}, {40, 5, 5},
	} {
		if from, to, ok := p.Plan(sizes); ok {
			t.Errorf("%v: merge %d to %d", sizes, from, to)
		}
	}
	if from, to, ok := p.Plan([]int64{90, 60, 30, 30}); !ok ||
		from != 1 || to != 3 {
		t.Error("the first that fit:", from, to, ok)
	}
}

// TestMergeSpoilt merges a segment that has been changed or cut since it
// was opened, or removed.
//
//	tests: Merge, openStream
//	behaviour: a source that does not check fails the merge, leaving no file
//	anti-test of: TestMergeKeeps
//	ft:id=karl.segment.merge.spoilt
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestMergeSpoilt(t *testing.T) {
	t.Parallel()
	for how, spoil := range map[string]func(path string) error{
		"cut": func(path string) error { return os.Truncate(path, 9) },
		"changed": func(path string) error {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			b[3000] ^= 1
			return os.WriteFile(path, b, 0o600)
		},
		"gone": os.Remove,
	} {
		dir := t.TempDir()
		a, b := lined(t, dir, 0, 300), lined(t, dir, 300, 300)
		if err := spoil(b.Path()); err != nil {
			t.Fatal(err)
		}
		m := filepath.Join(dir, "m")
		s, err := Merge(m, Merging{Joins: firsts,
			Sources: []Source{{Seg: a}, {Seg: b}}}, unsynced)
		if s != nil || err == nil {
			t.Error(how, "merged:", err)
		}
		for _, left := range []string{m, m + temporary} {
			if _, err := os.Stat(left); !os.IsNotExist(err) {
				t.Error(how, "left", left)
			}
		}
	}
}

// TestNumbersPastRoom gives a merge's numbering documents and lengths that
// 32 bits or an int do not hold.
//
//	tests: Numbers.Of, Numbers.after, IntOf, Count32
//	behaviour: a number past the room is damage, not one it cuts down to
//	anti-test of: TestMergeKeeps
//	ft:id=karl.segment.merge.past_room
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestNumbersPastRoom(t *testing.T) {
	t.Parallel()
	for what, read := range map[string]func(){
		"a document": func() { Numbers{Base: 10}.Of(1<<32 + 7) },
		"a length":   func() { Numbers{}.after(0, 1<<32+1) },
		"a place":    func() { IntOf(1 << 63) },
		"a count":    func() { Count32(-1) },
	} {
		err := Guard(func() error { read(); return nil })
		if !errors.Is(err, ErrDamaged) {
			t.Error(what, "past the room was taken:", err)
		}
	}
	if Unsigned(-1) != 0 || Unsigned(7) != 7 || IntOf(7) != 7 {
		t.Error(Unsigned(-1), Unsigned(7), IntOf(7))
	}
}
