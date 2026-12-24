package stream

import (
	"context"
	"iter"
	"time"
)

// ReadOn begins a read of a source that goes on from where an earlier one
// stopped. The state is what that one reached, and nil when there is none.
type ReadOn func(ctx context.Context, state []byte,
	index Index) (Reading, error)

// Reading is one read of a source that can be read on.
type Reading struct {
	// Again says the source is read from its start, so that what was
	// indexed for it no longer holds.
	Again bool
	// Modified is when the file was last written, as it was listed.
	Modified time.Time
	// Items gives what is new, in order. It can be ranged over once.
	Items iter.Seq2[Item, error]
	// Reached gives the state to read on from and the lines not yet given
	// to the index, once Items has been ranged over to its end.
	//
	// The state is nil when the next read must start again. It is to be
	// saved with the last of the items, or not at all.
	Reached func() ([]byte, []Line)
	// Account says what became of the units this read took in, once Items
	// has been ranged over.
	Account func() Account
}

// Line is where one line of a source lies, and one thing it can be found
// by. A line with several has several of these.
type Line struct {
	// Ref is a hash of what the line can be found by.
	Ref int64
	// Number counts the lines from one.
	Number int64
	// Offset and Length are its bytes, the newline among them.
	Offset, Length int64
}

// Index holds the lines of one copy of a source.
type Index interface {
	// Find gives the lines held under any of the refs.
	Find(ctx context.Context, refs []int64) ([]Line, error)
	// Add takes lines. One already held is left as it is.
	Add(ctx context.Context, lines []Line) error
}

// Reach is what a read of one copy of a source got to.
type Reach struct {
	// Copy names the copy. Empty keeps no state or lines.
	Copy string
	// State is what to read on from. Empty means start again.
	State []byte
	// Lines are those not yet in the copy's index.
	Lines []Line
	// Modified is when the file read was last written.
	Modified time.Time
	// Close, when set, is called in the transaction with how many of the
	// items were new and how many the session then holds, and gives the
	// marks to write with them.
	Close func(added, held int64) map[string]string
}
