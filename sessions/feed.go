package sessions

import (
	"io"
	"iter"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// fed is one thing vulture gives: an event, or a queue operation, which no
// event carries.
type fed struct {
	// of is the event, or nil for a queue operation.
	of *vulturev1.Event
	// queued is the queue operation, or nil.
	queued *vulture.Queued
	// line is where the queue operation is.
	line int64
}

// packed ends the name of a compressed rollout.
const packed = ".zst"

// feed reads the session. A transcript of lines goes through Scan, which
// tells of queued messages, and lets karl count the lines itself.
func (asked reading) feed() iter.Seq2[fed, error] {
	if asked.platform == claude || asked.platform == codex {
		return asked.scanned
	}
	return asked.listed
}

// listed reads a session through the library.
func (asked reading) listed(yield func(fed, error) bool) {
	for of, err := range asked.library.Events(asked.session) {
		if !yield(fed{of: of}, err) {
			return
		}
	}
}

// described is the library's own record that describes the session. Scan
// knows nothing of where a subagent's file lies, so the parent, call and
// title that its place gives are only on this one.
func (asked reading) described() (*vulturev1.Event, error) {
	for of, err := range asked.library.Events(asked.session) {
		if err != nil || of.GetRecord().HasAbout() {
			return of, err
		}
	}
	return nil, nil
}

// lines opens a transcript as its lines, unpacked if it is packed, and
// has each whole one counted as it goes by.
func (asked reading) lines() (io.Reader, func(), error) {
	file, err := os.Open(asked.session.GetPath())
	if err != nil {
		return nil, nil, err
	}
	from, done := io.Reader(file), func() { _ = file.Close() }
	if strings.HasSuffix(file.Name(), packed) {
		one := zstd.WithDecoderConcurrency(1)
		unpacked, err := zstd.NewReader(file, one)
		if err != nil {
			done()
			return nil, nil, err
		}
		from = unpacked
		done = func() { unpacked.Close(); _ = file.Close() }
	}
	// The read under way is asked for as each line ends.
	take := func(line claim) { asked.books.now.took(line) }
	return io.TeeReader(from, &claimer{take: take}), done, nil
}

// scanned opens a transcript for vulture to scan line by line.
func (asked reading) scanned(yield func(fed, error) bool) {
	from, done, err := asked.lines()
	if err != nil {
		yield(fed{}, err)
		return
	}
	defer done()
	placed, err := asked.described()
	if err != nil {
		yield(fed{}, err)
		return
	}
	for seen, err := range vulture.Scan(from, asked.session.GetId()) {
		if err != nil {
			yield(fed{}, err)
			return
		}
		if !line(seen, placed, yield) {
			return
		}
	}
}

// line yields a line's events and then its queue operation, and reports
// whether the caller wants more. The record that describes the session is
// given as placed has it.
func line(seen vulture.Seen, placed *vulturev1.Event,
	yield func(fed, error) bool) bool {
	for _, of := range seen.Events() {
		if placed != nil && of.GetRecord().HasAbout() {
			of = placed
		}
		if !yield(fed{of: of}, nil) {
			return false
		}
	}
	queued := seen.Queued()
	return queued == nil ||
		yield(fed{queued: queued, line: seen.Line()}, nil)
}
