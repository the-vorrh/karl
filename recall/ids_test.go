// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"bytes"
	"slices"
	"testing"

	"pgregory.net/rapid"
)

// addedWhole is an add as it was before a place was remembered: the list
// read whole, and written whole again if the id is new to it.
func addedWhole(ids []int64, id int64) []int64 {
	at, has := slices.BinarySearch(ids, id)
	if has {
		return ids
	}
	return slices.Insert(ids, at, id)
}

// TestIdsAsAddedWhole adds ids in order and out of it, near and far apart,
// to lists that are now and then listed afresh, and holds what is kept to
// what reading each list whole gives.
//
//	tests: idList.add, listed, idList.all
//	behaviour: a list is the same however its ids came
//	anti-test of: TestIdsPassedAreNotReadAgain
//	ft:id=karl.recall.ids.as_whole
//	ft:role=correctness
//	ft:inputs=property
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestIdsAsAddedWhole(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		var got idList
		var want []int64
		next := int64(1)
		for range rapid.IntRange(1, 60).Draw(t, "steps") {
			switch rapid.IntRange(0, 9).Draw(t, "what") {
			case 0:
				// As a session that lets ids go is listed again.
				want = slices.DeleteFunc(want, func(int64) bool {
					return rapid.Bool().Draw(t, "goes")
				})
				got = listed(want)
				continue
			case 1, 2, 3:
				next = rapid.Int64Range(1, 300).Draw(t, "anywhere")
			case 4:
				next = rapid.Int64Range(1, 1<<40).Draw(t, "far")
			default:
				next += rapid.Int64Range(0, 3).Draw(t, "on")
			}
			got.add(next)
			want = addedWhole(want, next)
			whole := listed(want)
			if !bytes.Equal(got.steps, whole.steps) ||
				got.last != whole.last {
				t.Fatalf("after %d: %v, last %d, want %v", next,
					got.all(), got.last, want)
			}
		}
	})
}

// TestIdsPassedAreNotReadAgain adds, in order, ids a long list has, as
// following a session already listed does. What has been passed is written
// over, so that reading it again would show, and nothing is allocated.
//
//	tests: idList.add
//	behaviour: ids in order cost the same however long the list is
//	ft:id=karl.recall.ids.passed
//	ft:role=hot-path
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestIdsAsAddedWhole
//	added: 2026-12-23
func TestIdsPassedAreNotReadAgain(t *testing.T) {
	for _, n := range []int64{100, 100_000} {
		var ids []int64
		for id := range n {
			ids = append(ids, 3*id+2)
		}
		l := listed(ids)
		size := len(l.steps)
		for _, id := range ids {
			from := l.at
			l.add(id)
			if l.id != id || len(l.steps) != size {
				t.Fatalf("of %d ids, %d was looked for from the start", n,
					id)
			}
			for i := from; i < l.at; i++ {
				l.steps[i] = 0x7f
			}
		}
		at := 0
		l = listed(ids)
		if got := testing.AllocsPerRun(int(n)-1, func() {
			l.add(ids[at])
			at++
		}); got != 0 {
			t.Errorf("of %d ids, each listed one allocates %v", n, got)
		}
	}
	// A list cut short in a step is left as it is, and read so far.
	short := idList{steps: []byte{4, 0x80}, last: 9}
	short.add(7)
	if got := short.all(); !slices.Equal(got, []int64{4}) ||
		!bytes.Equal(short.steps, []byte{4, 0x80}) {
		t.Errorf("a cut list became %x, read as %v", short.steps, got)
	}
}
