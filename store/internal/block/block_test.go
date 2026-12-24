// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package block

import (
	"bytes"
	"errors"
	"testing"

	"pgregory.net/rapid"
)

// packed is some events laid into as many blocks as they need, with where
// each went.
type packed struct {
	blocks []*Block
	in     []int
	starts []int
}

// pack lays events in turn, starting a block when one has no room.
func pack(events [][]byte) packed {
	p := packed{blocks: []*Block{{}}}
	for _, e := range events {
		start, ok := p.blocks[len(p.blocks)-1].Add(e)
		if !ok {
			p.blocks = append(p.blocks, &Block{})
			start, _ = p.blocks[len(p.blocks)-1].Add(e)
		}
		p.in = append(p.in, len(p.blocks)-1)
		p.starts = append(p.starts, start)
	}
	return p
}

// anyEvent draws an event, sometimes empty and sometimes past the limit.
func anyEvent(t *rapid.T) []byte {
	size := rapid.OneOf(rapid.IntRange(0, 200), rapid.IntRange(0, 60_000),
		rapid.IntRange(Limit-2, Limit+2)).Draw(t, "size")
	b := rapid.Byte().Draw(t, "fill")
	return bytes.Repeat([]byte{b}, size)
}

// TestPackedEventsComeBack lays events, compresses and unpacks each block,
// and cuts every event out again.
//
//	tests: Block.Add, Open, Block.At
//	behaviour: gives back any events laid, compressed and cut out
//	ft:id=karl.block.block.packed_events_come_back
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestPackedEventsComeBack(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		events := rapid.SliceOfN(rapid.Custom(anyEvent), 1, 30).Draw(t, "e")
		p := pack(events)
		for i, e := range events {
			b := p.blocks[p.in[i]]
			if b.Size() > Limit && len(e) > 0 && len(e) != b.Size() {
				t.Fatalf("a block of %d holds more than one", b.Size())
			}
			opened, err := Open(b.Frame(), b.Size())
			if err != nil {
				t.Fatal(err)
			}
			got, err := opened.At(p.starts[i], len(e))
			if err != nil || !bytes.Equal(got, e) {
				t.Fatalf("event %d came back changed: %v", i, err)
			}
		}
	})
}

// TestAddFillsToTheLimit takes a block exactly to the limit and no further.
//
//	tests: Block.Add
//	behaviour: fills a block to the limit and no further
//	ft:id=karl.block.block.add_fills_to_the_limit
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAddFillsToTheLimit(t *testing.T) {
	var b Block
	if start, ok := b.Add(make([]byte, Limit-1)); !ok || start != 0 {
		t.Fatal("an empty block had no room")
	}
	if start, ok := b.Add([]byte{1}); !ok || start != Limit-1 {
		t.Fatal("the last byte did not fit")
	}
	if _, ok := b.Add([]byte{1}); ok || b.Size() != Limit {
		t.Fatalf("a full block took more, to %d", b.Size())
	}
}

// TestDamageIsSeen flips each byte of a frame in turn. What is read must
// then be what was laid, or an error.
//
//	tests: Open
//	behaviour: never gives other bytes for a flipped frame in silence
//	ft:id=karl.block.block.damage_is_seen
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestDamageIsSeen(t *testing.T) {
	var b Block
	for i := range 200 {
		b.Add([]byte{byte(i), byte(i * 7), byte(i % 3), 'w', 'o', 'r', 'd'})
	}
	frame, refused := b.Frame(), 0
	for i := range frame {
		bad := bytes.Clone(frame)
		bad[i] ^= 0x10
		got, err := Open(bad, b.Size())
		if err != nil {
			refused++
			if !errors.Is(err, ErrDamaged) {
				t.Fatalf("byte %d: %v", i, err)
			}
		} else if !bytes.Equal(got.raw, b.raw) {
			t.Fatalf("byte %d flipped gave other bytes in silence", i)
		}
	}
	if refused < len(frame)*9/10 {
		t.Fatalf("only %d of %d flips were refused", refused, len(frame))
	}
}

// TestWrongSizeAndPlace refuses a frame of another size, and a cut outside
// the block.
//
//	tests: Open, Block.At
//	behaviour: refuses a wrong size or a cut outside the block
//	anti-test of: TestPackedEventsComeBack
//	ft:id=karl.block.block.wrong_size_and_place
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestWrongSizeAndPlace(t *testing.T) {
	var b Block
	b.Add([]byte("abc"))
	for _, size := range []int{2, 4, -1} {
		if _, err := Open(b.Frame(), size); !errors.Is(err, ErrDamaged) {
			t.Errorf("size %d gave %v", size, err)
		}
	}
	for _, cut := range [][2]int{{0, 4}, {4, 0}, {-1, 1}, {1, -1}, {3, 1}} {
		if _, err := b.At(cut[0], cut[1]); !errors.Is(err, ErrDamaged) {
			t.Errorf("cut %v gave %v", cut, err)
		}
	}
}
