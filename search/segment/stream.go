package segment

import (
	"fmt"
	"io"
	"os"
)

// A merge reads each segment from front to back. It does so from the file,
// a little at a time, so that no segment is ever held whole or left in the
// file cache.

const (
	// windowSize is how much of a file is read at once, and windows how
	// many such runs are kept: a walk of a dictionary reads its entries
	// and, at the end of it, where its blocks start.
	windowSize = 16 * chunkSize
	windows    = 3
)

// window is a run of a file that is held.
type window struct {
	from int
	buf  []byte
	used int
}

// openStream reads a segment from its file rather than a map of it. It is
// for one reader, front to back.
func openStream(path string) (*Segment, error) {
	// #nosec G304 -- an index's own file, under the folder karl is given
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	uncached(f)
	info, err := f.Stat()
	if err != nil || info.Size() < int64(headSize+footSize) {
		_ = f.Close()
		return nil, fmt.Errorf("segment: %s: %w", path, ErrDamaged)
	}
	s := &Segment{path: path, file: f, size: int(info.Size()),
		held: make([]window, windows)}
	s.refs.Store(1)
	if err := Guard(s.parse); err != nil {
		s.Release()
		return nil, fmt.Errorf("segment: %s: %w", path, err)
	}
	return s, nil
}

// raw gives the bytes from one place to another, unchecked: from the map,
// or read from the file.
func (s *Segment) raw(from, to int) []byte {
	if s.file == nil {
		return s.data[from:to:to]
	}
	buf := make([]byte, to-from)
	if _, err := s.file.ReadAt(buf, int64(from)); err != nil &&
		err != io.EOF {
		panic(fmt.Errorf("%w: %w", ErrDamaged, err))
	}
	return buf
}

// streamed gives bytes within what the sums cover from the run held that
// has them, reading one if none does in place of the longest unused. What
// it gave before stays as it was.
func (s *Segment) streamed(from, to int) []byte {
	s.clock++
	oldest := 0
	for i := range s.held {
		w := &s.held[i]
		if from >= w.from && to <= w.from+len(w.buf) {
			w.used = s.clock
			return w.buf[from-w.from : to-w.from : to-w.from]
		}
		if w.used < s.held[oldest].used {
			oldest = i
		}
	}
	start := from - from%chunkSize
	end := max(start+windowSize, (to+chunkSize-1)/chunkSize*chunkSize)
	w := window{from: start, used: s.clock,
		buf: s.raw(start, min(end, s.covered))}
	for c := start / chunkSize; c*chunkSize < start+len(w.buf); c++ {
		s.match(c, w.buf[c*chunkSize-start:])
	}
	s.held[oldest] = w
	return w.buf[from-start : to-start : to-start]
}
