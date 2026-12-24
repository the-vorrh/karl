// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package block

import (
	"bytes"
	"fmt"
	"math/rand"
	"runtime"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// wording is made-up words to a size, which pack as speech does.
func wording(size int) []byte {
	r := rand.New(rand.NewSource(1))
	var b bytes.Buffer
	for b.Len() < size {
		fmt.Fprintf(&b, "w%x ", r.Intn(1<<r.Intn(16)))
	}
	return b.Bytes()[:size]
}

// live is the heap in use once all that can be has been collected.
func live() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// TestNothingLargeIsKept packs and unpacks a large event and looks at what
// is still held once it is let go. It runs alone, the heap being everyone's.
//
//	tests: Block.Frame, Open
//	behaviour: keeps nothing near the size of a large event it has handled
//	ft:id=karl.store.block.nothing_kept
//	ft:role=performance
//	ft:inputs=seeded-rng:1
//	ft:constraints=process-wide
//	ft:objective=compactness
//	ft:no-antitest=census
//	added: 2026-12-23
func TestNothingLargeIsKept(t *testing.T) {
	const size = 16 << 20
	event := wording(size)
	before := live()
	var b Block
	b.Add(event)
	frame := b.Frame()
	got, err := Open(frame, size)
	if err != nil || got.Size() != size {
		t.Fatal(err)
	}
	b, got = Block{}, nil
	// The frame itself is still held, and nothing near another event.
	kept := live() - before - int64(len(frame))
	if kept > size/4 {
		t.Errorf("%d MB kept after 16 MB handled", kept>>20)
	}
	runtime.KeepAlive(event)
	runtime.KeepAlive(frame)
}

// TestFramesAlreadyWrittenOpen reads frames packed with the settings blocks
// were first written with.
//
//	tests: Open
//	behaviour: opens frames written with a wider window than is used now
//	ft:id=karl.store.block.old_frames
//	ft:role=regression
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-by=TestDamageIsSeen
//	added: 2026-12-23
func TestFramesAlreadyWrittenOpen(t *testing.T) {
	t.Parallel()
	first, _ := zstd.NewWriter(nil, zstd.WithEncoderCRC(true))
	for _, size := range []int{100, Limit, Limit + 1, 1 << 20} {
		event := wording(size)
		got, err := Open(first.EncodeAll(event, nil), size)
		if err != nil {
			t.Fatal(size, err)
		}
		if at, err := got.At(0, size); err != nil ||
			!bytes.Equal(at, event) {
			t.Errorf("%d bytes came back otherwise: %v", size, err)
		}
	}
}
