// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package segment

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// castagnoliSum is the checksum, reckoned apart from the package.
func castagnoliSum(b []byte) uint32 {
	return crc32.Checksum(b, crc32.MakeTable(crc32.Castagnoli))
}

// sealedFile ends a file whose head and sections are b and whose table is
// given: the sums of each 16 KB, and the foot.
func sealedFile(b, table []byte, words uint64) []byte {
	le := binary.LittleEndian
	at := len(b)
	var sums []byte
	for from := 0; from < at; from += 16 << 10 {
		sums = le.AppendUint32(sums,
			castagnoliSum(b[from:min(from+16<<10, at)]))
	}
	end := append(append([]byte(nil), table...), sums...)
	end = le.AppendUint64(end, uint64(at))
	end = le.AppendUint64(end, uint64(at+len(table)))
	end = le.AppendUint64(end, words)
	end = le.AppendUint32(end, castagnoliSum(end))
	return append(append(append([]byte(nil), b...), end...), "GESK"...)
}

// built is a file made by hand, to check the reader against the layout as
// the package says it is: ids as documents, each with its own id's low byte
// for its field, and one dictionary of those keys.
func built(ids []int64, keys []string) []byte {
	le := binary.LittleEndian
	b := append([]byte("KSEG\x02"), 1, 0)
	docs := len(b)
	words := uint64(0)
	for _, id := range ids {
		b = le.AppendUint64(b, uint64(id))
		b = append(le.AppendUint32(b, uint32(id*2)), byte(id))
		words += uint64(uint32(id * 2))
	}
	dict := len(b)
	var starts []int
	for i, k := range keys {
		if i%blockKeys == 0 {
			starts = append(starts, len(b)-dict)
		}
		b = append(binary.AppendUvarint(append(b, 0), uint64(len(k))), k...)
		b = append(binary.AppendUvarint(b, uint64(len(k))), k...)
	}
	for _, at := range starts {
		b = le.AppendUint64(b, uint64(at))
	}
	b = le.AppendUint32(b, uint32(len(starts)))
	table := encodeTable(nil, []section{{docsName, docs, dict - docs},
		{"words", dict, len(b) - dict}})
	return sealedFile(b, table, words)
}

// saved writes bytes to a file of its own.
func saved(t *testing.T, b []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// some are keys enough for several blocks, in order.
func some() []string {
	var keys []string
	for i := range 3*blockKeys + 5 {
		keys = append(keys, fmt.Sprintf("k%04d", 2*i))
	}
	return keys
}

// documents checks that each id is found, with its length and field, and
// that what lies between them is not.
func documents(t *testing.T, s *Segment, ids []int64) {
	t.Helper()
	for i, id := range ids {
		n, ok := s.Find(id)
		got, words, field := s.Doc(n)
		if !ok || n != i || got != id || words != uint32(id*2) ||
			field[0] != byte(id) {
			t.Fatalf("doc %d: %d %v %d %v", id, n, ok, words, field)
		}
		if _, ok := s.Find(id + 1); ok {
			t.Fatalf("found %d, which is not there", id+1)
		}
	}
}

// lookups checks that every key is got, and that a walk from anywhere
// begins at the first key not before it.
func lookups(t *testing.T, d Dict, keys []string) {
	t.Helper()
	for i, k := range keys {
		value, ok := d.Get(k)
		if !ok || string(value) != k {
			t.Fatalf("Get %q: %q %v", k, value, ok)
		}
		e := d.From([]byte(k + "x"))
		if more := e.Next(); more != (i+1 < len(keys)) ||
			more && string(e.Key) != keys[i+1] {
			t.Fatalf("From past %q: %q %v", k, e.Key, more)
		}
	}
	e, n := d.All(), 0
	for e.Next() {
		n++
	}
	if n != len(keys) {
		t.Fatalf("walked %d of %d", n, len(keys))
	}
}

// TestRead reads a file made by hand.
//
//	tests: Open, Segment.Find, Dict.Get, Dict.From
//	behaviour: documents and keys are found where the layout puts them
//	anti-test of: TestSpoilt
//	ft:id=karl.segment.read.layout
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestSpoilt
//	added: 2026-12-23
func TestRead(t *testing.T) {
	t.Parallel()
	ids, keys := []int64{3, 8, 20, 21 + 1}, some()
	s, err := Open(context.Background(), saved(t, built(ids, keys)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	if s.Len() != len(ids) || s.Width() != 1 {
		t.Fatalf("%d documents of width %d", s.Len(), s.Width())
	}
	documents(t, s, ids)
	lookups(t, s.Dict("words"), keys)
	if _, ok := s.Dict("none").Get("k0000"); ok {
		t.Fatal("a dictionary that is not there holds a key")
	}
	if err := s.Verify(context.Background()); err != nil ||
		s.Words() != 2*(3+8+20+22) {
		t.Fatal("sound, of", s.Words(), "words:", err)
	}
	for _, n := range []int{-1, len(ids)} {
		err := Guard(func() error { s.Doc(n); return nil })
		if !errors.Is(err, ErrDamaged) {
			t.Error("gave document", n, err)
		}
	}
}

// used opens bytes as they would be a map, and reads all of them.
func used(b []byte) error {
	s := &Segment{data: b, size: len(b)}
	if len(b) < headSize+footSize {
		return ErrDamaged
	}
	if err := Guard(s.parse); err != nil {
		return err
	}
	return read(s)
}

// TestSpoilt cuts a file at every length and changes each of its bytes.
//
//	tests: Open, Segment.read
//	behaviour: a cut or changed file is refused when opened or first read
//	anti-test of: TestRead
//	ft:id=karl.segment.read.spoilt
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestSpoilt(t *testing.T) {
	t.Parallel()
	whole := built([]int64{3, 8}, []string{"a", "b"})
	if err := used(whole); err != nil {
		t.Fatal(err)
	}
	for n := range whole {
		changed := append([]byte(nil), whole...)
		changed[n] ^= 0x10
		for what, b := range [][]byte{whole[:n], changed} {
			if err := used(b); !errors.Is(err, ErrDamaged) {
				t.Fatalf("%d at %d: %v", what, n, err)
			}
		}
	}
	for _, b := range [][]byte{whole[:headSize], whole[:len(whole)-1]} {
		s, err := Open(context.Background(), saved(t, b))
		if !errors.Is(err, ErrDamaged) {
			t.Fatalf("opened %d bytes: %v %v", len(b), s, err)
		}
	}
	gone := filepath.Join(t.TempDir(), "gone")
	if _, err := Open(context.Background(),
		gone); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("opened what is not there:", err)
	}
}

// TestCheckedWhenRead changes a byte far into a file, which opens, and is
// refused when what is there is read, and by a check of the whole.
//
//	tests: Segment.read, Segment.Verify
//	behaviour: a chunk is checked when first read, and not at open
//	anti-test of: TestRead
//	ft:id=karl.segment.read.lazy
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCheckedWhenRead(t *testing.T) {
	t.Parallel()
	ids := make([]int64, 5000)
	for i := range ids {
		ids[i] = int64(2 * i)
	}
	b := built(ids, []string{"a"})
	b[13*2000] ^= 1
	s, err := Open(context.Background(), saved(t, b))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	if err := Guard(func() error { s.ID(3); return nil }); err != nil {
		t.Fatal("a sound chunk:", err)
	}
	err = Guard(func() error { s.ID(2000); return nil })
	whole := s.Verify(context.Background())
	if !errors.Is(err, ErrDamaged) || !errors.Is(whole, ErrDamaged) {
		t.Fatal(err, whole)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Verify(ended); !errors.Is(err, context.Canceled) {
		t.Fatal("verified on:", err)
	}
}

// TestGlanced glances at a changed document before it is read.
//
//	tests: Segment.Glance, Segment.Doc
//	behaviour: a glance matches no sum, and so hides no damage from a read
//	anti-test of: TestRead
//	ft:id=karl.segment.read.glanced
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestGlanced(t *testing.T) {
	t.Parallel()
	ids := make([]int64, 5000)
	for i := range ids {
		ids[i] = int64(2 * i)
	}
	b := built(ids, []string{"a"})
	// A document of one byte of fields, far enough in to be unread.
	at := headSize + 2000*(idSize+lenSize+1) + idSize + lenSize
	b[at] ^= 1
	s, err := Open(context.Background(), saved(t, b))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	if got := s.Glance(2000); len(got) != 1 || got[0] != b[at] {
		t.Fatal("glanced", got)
	}
	err = Guard(func() error { s.Doc(2000); return nil })
	if !errors.Is(err, ErrDamaged) {
		t.Error("damage was not seen after a glance:", err)
	}
	for _, n := range []int{-1, len(ids)} {
		err := Guard(func() error { s.Glance(n); return nil })
		if !errors.Is(err, ErrDamaged) {
			t.Error("glanced at document", n, err)
		}
	}
}

// TestStopped opens with a context that has ended.
//
//	tests: Open
//	behaviour: checking a file stops when its context ends
//	anti-test of: TestRead
//	ft:id=karl.segment.read.stopped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestStopped(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	path := saved(t, built([]int64{3}, []string{"a"}))
	if _, err := Open(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("opened: %v", err)
	}
}

// TestCutUnder cuts a file after it is opened, and reads past its new end.
//
//	tests: Guard
//	behaviour: a fault in a map is an error and not the end of the process
//	anti-test of: TestRead
//	ft:id=karl.segment.read.cut-under
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCutUnder(t *testing.T) {
	t.Parallel()
	ids := make([]int64, 8000)
	for i := range ids {
		ids[i] = int64(2 * i)
	}
	path := saved(t, built(ids, []string{"a"}))
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	if err := os.Truncate(path, int64(headSize)); err != nil {
		t.Fatal(err)
	}
	var last int64
	err = Guard(func() error {
		last = s.ID(s.Len() - 1)
		return nil
	})
	if !errors.Is(err, ErrDamaged) {
		t.Fatalf("read %d past the end of a cut file: %v", last, err)
	}
}

// TestGuardPasses panics for a reason that is not the file's.
//
//	tests: Guard
//	behaviour: a panic that is not of a segment goes on
//	anti-test of: TestCutUnder
//	ft:id=karl.segment.read.other-panic
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestGuardPasses(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("the panic was swallowed")
		}
	}()
	err := Guard(func() error { panic("a fault of the program's own") })
	t.Error("returned", err)
}

// TestHeld releases a segment that two hold.
//
//	tests: Segment.Acquire, Segment.Release, Segment.Last
//	behaviour: the map is let go by the last holder and not before
//	ft:id=karl.segment.read.held
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestHeld(t *testing.T) {
	t.Parallel()
	path := saved(t, built([]int64{3}, []string{"a"}))
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	gone := 0
	s.Last(func() { gone++ })
	s.Acquire()
	s.Release()
	if gone != 0 || s.ID(0) != 3 {
		t.Fatal("let go while held")
	}
	s.Release()
	if gone != 1 {
		t.Fatalf("let go %d times", gone)
	}
}

// read reads all of a segment, as a search might, under Guard.
func read(s *Segment) error {
	return Guard(func() error {
		for i := range s.Len() {
			s.Doc(i)
		}
		s.Find(8)
		for _, name := range s.Dicts() {
			d := s.Dict(name)
			for e := d.All(); e.Next(); {
			}
			d.Get("k0100")
		}
		return nil
	})
}

// reseal gives changed bytes the sums they should have, as damage done
// before a file is summed would: the foot says where its parts were.
func reseal(b []byte) []byte {
	le := binary.LittleEndian
	foot := len(b) - footSize
	at, sums := le.Uint64(b[foot:]), le.Uint64(b[foot+8:])
	if at > sums || sums > uint64(foot) {
		return b
	}
	return sealedFile(b[:at], b[at:sums], le.Uint64(b[foot+16:]))
}

// TestBounds changes each byte of a file whose checksum still holds, to
// the least and the most it can be, and reads all of it.
//
//	tests: Open, Dict.Get, Entries.Next
//	behaviour: no damage past the checksum can crash a reader
//	anti-test of: TestRead
//	ft:id=karl.segment.read.bounds
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestBounds(t *testing.T) {
	t.Parallel()
	whole := built([]int64{3, 8}, some()[:blockKeys+6])
	refused := 0
	for n := range len(whole) - footSize {
		for _, to := range []byte{0x00, 0xff, whole[n] + 1} {
			b := append([]byte(nil), whole...)
			b[n] = to
			// The bytes stand for the map, so no file is needed.
			sealed := reseal(b)
			s := &Segment{data: sealed, size: len(sealed)}
			err := Guard(s.parse)
			if err == nil {
				err = read(s)
			}
			if err != nil {
				refused++
			}
			if err != nil && !errors.Is(err, ErrDamaged) {
				t.Fatalf("byte %d as %x: %v", n, to, err)
			}
		}
	}
	if refused == 0 {
		t.Fatal("no damage was noticed")
	}
}

// TestLyingTable opens files whose sums hold and whose table of sections
// says what cannot be.
//
//	tests: Open, decodeTable, newDict
//	behaviour: a table that cannot be true is damage
//	anti-test of: TestRead
//	ft:id=karl.segment.read.table
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestLyingTable(t *testing.T) {
	t.Parallel()
	head := append([]byte("KSEG\x02"), 1, 0)
	body := append(head, 0, 0)
	docs := section{docsName, len(head), 0}
	for what, table := range map[string][]byte{
		"no table": nil,
		"a dictionary too small to say its size": encodeTable(nil,
			[]section{docs, {"words", len(head), 2}}),
		"a section named and not given": encodeTable(nil,
			[]section{docs})[:1],
	} {
		err := used(sealedFile(body, table, 0))
		if !errors.Is(err, ErrDamaged) {
			t.Error(what, err)
		}
	}
}

// spread is a segment of many chunks: more than a streamed one holds at
// once.
func spread(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s")
	w, err := Create(path, 8, Sync)
	if err != nil {
		t.Fatal(err)
	}
	// Each document is 20 bytes, so this is past four windows.
	for id := range int64(4 * windowSize / 16) {
		w.Doc(id, uint32(id), binary.LittleEndian.AppendUint64(nil,
			uint64(id)))
	}
	s, err := w.Finish()
	if err != nil {
		t.Fatal(err)
	}
	s.Release()
	return path
}

// TestStreamedAsMapped writes a file of many chunks to the disk, and reads
// it through a map and from the file, in an order that goes back and
// forth.
//
//	tests: Writer.put, Sync, openStream, Segment.streamed
//	behaviour: a streamed file reads as a mapped one does, in any order
//	ft:id=karl.segment.read.streamed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestStreamFails
//	added: 2026-12-23
func TestStreamedAsMapped(t *testing.T) {
	t.Parallel()
	path := spread(t)
	mapped, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer mapped.Release()
	streamed, err := openStream(path)
	if err != nil {
		t.Fatal(err)
	}
	defer streamed.Release()
	if err := mapped.Verify(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Windows apart, back to the first, and on to ones not yet held.
	far := mapped.Len() / 4
	for i, n := range []int{0, far, 2 * far, 0, 3 * far, far, 0,
		4*far - 1, 2 * far, 1} {
		id, words, field := streamed.Doc(n)
		want, has, is := mapped.Doc(n)
		if id != want || words != has || !bytes.Equal(field, is) {
			t.Fatal(i, "at", n, "read", id, words, field)
		}
	}
}

// TestStreamFails takes the file from under a streamed segment.
//
//	tests: Segment.raw, Guard
//	behaviour: a read that fails is damage, and not the end of the process
//	anti-test of: TestStreamedAsMapped
//	ft:id=karl.segment.read.stream_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestStreamFails(t *testing.T) {
	t.Parallel()
	s, err := openStream(spread(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	if err := s.file.Close(); err != nil {
		t.Fatal(err)
	}
	err = Guard(func() error { s.ID(s.Len() - 1); return nil })
	if !errors.Is(err, ErrDamaged) {
		t.Fatal("read from a closed file:", err)
	}
}
