// Package block packs events into blocks: events laid end to end, and the
// whole compressed as one frame with a checksum. It knows nothing of the
// database, only the bytes.
package block

import (
	"errors"
	"fmt"

	"github.com/klauspost/compress/zstd"
)

// Limit is the most a block holds before compression. Only an event larger
// than this goes over it, and it has a block to itself.
const Limit = 128 << 10

// ErrDamaged says that a frame is not what was packed.
var ErrDamaged = errors.New("block: damaged")

// encoder and decoder are shared, and safe to use from several goroutines.
// Their options are fixed and valid, so making them cannot fail.
//
// The encoder is one, and looks back no further than a block is long. By
// default it is one for each core, each keeping 16 MB of history.
var (
	encoder, _ = zstd.NewWriter(nil, zstd.WithEncoderCRC(true),
		zstd.WithWindowSize(Limit), zstd.WithEncoderConcurrency(1))
	decoder, _ = zstd.NewReader(nil)
)

// Block is events laid end to end. The zero Block is empty.
type Block struct {
	// raw is the events, not compressed.
	raw []byte
}

// Open unpacks a frame that should hold size bytes. A frame that does not
// unpack, fails its checksum or holds another size is ErrDamaged.
func Open(frame []byte, size int) (*Block, error) {
	raw, err := unpack(frame, size)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	if len(raw) != size {
		return nil, fmt.Errorf("%w: %d bytes, not %d",
			ErrDamaged, len(raw), size)
	}
	return &Block{raw: raw}, nil
}

// unpack unpacks a frame of size bytes. A decoder keeps hold of what it last
// gave, so a large one is given by a decoder of its own, dropped after.
func unpack(frame []byte, size int) ([]byte, error) {
	use := decoder
	if size > Limit {
		own, _ := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
		defer own.Close()
		use = own
	}
	return use.DecodeAll(frame, make([]byte, 0, max(size, 0)))
}

// Size is how many bytes are laid in the block.
func (b *Block) Size() int {
	return len(b.raw)
}

// Add lays an event at the end and says where it starts. It reports false,
// laying nothing, when the block has no room. An empty block always has,
// and takes a large event as it is, so the caller must not change it.
func (b *Block) Add(event []byte) (start int, ok bool) {
	start = len(b.raw)
	if start > 0 && start+len(event) > Limit {
		return 0, false
	}
	if start == 0 && len(event) >= Limit {
		b.raw = event[:len(event):len(event)]
		return 0, true
	}
	b.raw = append(b.raw, event...)
	return start, true
}

// Frame is the block compressed.
func (b *Block) Frame() []byte {
	return encoder.EncodeAll(b.raw, nil)
}

// At returns the length bytes laid at start, which the caller must not
// change.
func (b *Block) At(start, length int) ([]byte, error) {
	if start < 0 || length < 0 || start > len(b.raw)-length {
		return nil, fmt.Errorf("%w: no %d bytes at %d of %d",
			ErrDamaged, length, start, len(b.raw))
	}
	return b.raw[start : start+length : start+length], nil
}
