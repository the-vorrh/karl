package lines

import (
	"bytes"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// counter counts a file's lines as it goes by, apart from what reads them.
type counter struct {
	lines int64
	// open says the last line has no end yet.
	open bool
}

// Write takes what passed.
func (c *counter) Write(passed []byte) (int, error) {
	c.lines += int64(bytes.Count(passed, []byte{'\n'}))
	if len(passed) > 0 {
		c.open = passed[len(passed)-1] != '\n'
	}
	return len(passed), nil
}

// all is how many lines went by.
func (c *counter) all() int64 {
	if c.open {
		return c.lines + 1
	}
	return c.lines
}

// fate is what became of an event's line: kept, unless it is a finding that
// says a line was not read.
func fate(of *vulturev1.Event) string {
	switch of.GetFinding().GetKind() {
	case vulturev1.FindingKind_FINDING_KIND_UNKNOWN_TYPE:
		return stream.UnitUnknown
	case vulturev1.FindingKind_FINDING_KIND_OVER_CAP:
		return stream.UnitOverCap
	case vulturev1.FindingKind_FINDING_KIND_UNREADABLE,
		vulturev1.FindingKind_FINDING_KIND_TORN:
		return stream.UnitMalformed
	}
	return stream.UnitKept
}
