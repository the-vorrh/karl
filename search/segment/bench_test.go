// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package segment

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// many is how many segments an index of millions of events may be in.
const many = 25

// indexed writes a segment of so many keys, keeping it out of the file
// cache so that what reads it first reads the disk.
func indexed(b *testing.B, path string, keys int) *Segment {
	b.Helper()
	w, err := Create(path, 0, Sync)
	if err != nil {
		b.Fatal(err)
	}
	uncached(w.file)
	w.Dict("terms")
	value := make([]byte, 24)
	for i := range keys {
		w.Add(binary.BigEndian.AppendUint64([]byte("t"), uint64(i)), value)
	}
	s, err := w.Finish()
	if err != nil {
		b.Fatal(err)
	}
	return s
}

// sought is how long it takes to find that no segment has a word.
func sought(b *testing.B, all []*Segment, word string) time.Duration {
	b.Helper()
	start := time.Now()
	for _, s := range all {
		if _, ok := s.Dict("terms").Get(word); ok {
			b.Fatal("found", word)
		}
	}
	return time.Since(start)
}

// BenchmarkAbsent looks for words that no segment has, across as many
// segments as an index may be in, first and again. Run it with
// -benchtime=1x -v.
//
//	tests: Dict.Get, Segment.read
//	behaviour: reports a lookup across many segments, cold and warm
//	ft:id=karl.segment.read.absent
//	ft:role=performance
//	ft:inputs=inline
//	ft:constraints=deterministic;short-gated
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkAbsent(b *testing.B) {
	if testing.Short() {
		b.Skip("large")
	}
	for b.Loop() {
		dir := b.TempDir()
		var all []*Segment
		for i := range many {
			path := filepath.Join(dir, fmt.Sprint(i))
			all = append(all, indexed(b, path, 100_000))
		}
		cold := sought(b, all, "t\x00\x00\x00\x00\x00\x00\x10\x00x")
		warm := sought(b, all, "t\x00\x00\x00\x00\x00\x00\x10\x00x")
		other := sought(b, all, "t\x00\x00\x00\x00\x00\x01\x00\x00x")
		b.Logf("%d segments of %d MB: first %v, again %v, another "+
			"word %v", many, all[0].Size()/1e6, cold, warm, other)
		for _, s := range all {
			s.Release()
		}
	}
}

// BenchmarkVerify reads a large segment through and checks it, as after a
// fault. Run it with -benchtime=1x -v.
//
//	tests: Segment.Verify
//	behaviour: reports the rate a segment is checked at, cold and warm
//	ft:id=karl.segment.read.verify_rate
//	ft:role=performance
//	ft:inputs=inline
//	ft:constraints=deterministic;short-gated
//	ft:objective=throughput
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkVerify(b *testing.B) {
	if testing.Short() {
		b.Skip("large")
	}
	for b.Loop() {
		path := filepath.Join(b.TempDir(), "s")
		first := indexed(b, path, 6_000_000)
		first.Release()
		for _, when := range []string{"cold", "warm"} {
			s, err := Open(context.Background(), path)
			if err != nil {
				b.Fatal(err)
			}
			start := time.Now()
			if err := s.Verify(context.Background()); err != nil {
				b.Fatal(err)
			}
			took := time.Since(start)
			b.Logf("%s: %d MB checked in %v, %.0f MB/s", when,
				s.Size()/1e6, took, float64(s.Size())/1e6/
					took.Seconds())
			s.Release()
		}
		if err := os.Remove(path); err != nil {
			b.Fatal(err)
		}
	}
}
