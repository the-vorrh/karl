// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"errors"
	"math"
	"testing"
)

// backAt checks that the n-th document of a part is found at its place.
func backAt(t *testing.T, p places, part, n int) {
	t.Helper()
	at, err := p.of(part, n)
	if err != nil {
		t.Fatal(part, n, err)
	}
	if gotPart, gotN := p.find(at); gotPart != part || gotN != n {
		t.Errorf("document %d of part %d, placed at %d, found as %d "+
			"of %d", n, part, at, gotN, gotPart)
	}
}

// TestManyParts places documents over more parts than any split of a word
// into a part and a number would hold, some of them empty.
//
//	tests: runOf, places.of, places.find
//	behaviour: a place names one document however many parts there are
//	anti-test of: TestCrowded
//	ft:id=karl.recall.places.many
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestManyParts(t *testing.T) {
	t.Parallel()
	lengths := make([]int, 70_000)
	for i := range lengths {
		lengths[i] = i % 3
	}
	p, err := runOf(append(lengths, 0))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []int{1, 2, 127, 128, 130, 65_536, 69_998} {
		for n := range lengths[part] {
			backAt(t, p, part, n)
		}
	}
	backAt(t, p, len(lengths), 0)
	backAt(t, p, len(lengths), 1<<25+1)
}

// TestCrowded goes to the last place there is, and past it.
//
//	tests: runOf, places.of
//	behaviour: past what a word can place is an error, not a wrong place
//	anti-test of: TestManyParts
//	ft:id=karl.recall.places.crowded
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCrowded(t *testing.T) {
	t.Parallel()
	p, err := runOf([]int{math.MaxUint32 - 9, 9, 0})
	if err != nil {
		t.Fatal(err)
	}
	backAt(t, p, 0, math.MaxUint32-10)
	backAt(t, p, 1, 8)
	backAt(t, p, 2, 0)
	if at, err := p.of(2, 1); !errors.Is(err, errCrowded) {
		t.Error("placed past the last:", at, err)
	}
	full := []int{math.MaxUint32, 1, 0}
	if p, err := runOf(full); !errors.Is(err, errCrowded) {
		t.Error("numbered past the last:", p, err)
	}
}
