package sessions

import (
	"bytes"
	"io"
)

// keptCap is the most the splitter holds on to between lines. A line may
// be any length: what vulture will not read, it says.
const keptCap = 1 << 20

// splitter passes a transcript through, and hands each whole line of it to
// a function. A last line with no newline is not handed on.
type splitter struct {
	// from is what is being read.
	from io.Reader
	// each takes a line with its newline. The bytes are the splitter's
	// again after it returns, unless the line is over keptCap.
	each func(off, length int64, line []byte)
	// off is where the line now being gathered starts.
	off int64
	// held is that line so far, and length counts all of it.
	held   []byte
	length int64
}

// Read reads on, and takes note of what passed.
func (s *splitter) Read(into []byte) (int, error) {
	n, err := s.from.Read(into)
	s.take(into[:n])
	return n, err
}

// take splits what passed into lines.
func (s *splitter) take(passed []byte) {
	for len(passed) > 0 {
		end := bytes.IndexByte(passed, '\n')
		if end < 0 {
			s.gather(passed)
			return
		}
		s.gather(passed[:end+1])
		s.hand()
		passed = passed[end+1:]
	}
}

// gather adds to the line.
func (s *splitter) gather(more []byte) {
	s.length += int64(len(more))
	s.held = append(s.held, more...)
}

// hand gives out the line gathered and starts the next.
func (s *splitter) hand() {
	s.each(s.off, s.length, s.held)
	s.off += s.length
	s.length, s.held = 0, s.held[:0]
	if cap(s.held) > keptCap {
		s.held = nil
	}
}
