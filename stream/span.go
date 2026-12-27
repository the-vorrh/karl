package stream

import (
	"time"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// Who is one party to a span: a session by its key, or everyone called by
// a name, in whatever session. One of the two is set.
type Who struct {
	Session string
	Name    string
}

// Span picks out events by time and by who. It is a cut across events, not
// a thing that holds them.
type Span struct {
	// From is the first moment in it, or zero for no beginning.
	From time.Time
	// To is the first moment after it, or zero while it is still open.
	To time.Time
	// Who is whose events, or empty for everyone's.
	Who []Who
	// Subs also takes in the subagents of whoever is followed, and
	// theirs. Without it they are left out, unless Who names one.
	Subs bool
	// Kinds is which kinds of event to give, or empty for all.
	Kinds []Kind
	// Roles is whose turns to give, or empty for every event. Only a turn
	// has a role.
	Roles []vulturev1.Role
	// Said is whose words to give, as Said and Sent read them, or empty.
	// recall applies it; the store, which does not read events so, does
	// not.
	Said []Speaker
	// Lookups also takes the calls that only looked into history, which
	// answers leave out. recall applies it too; the store cannot tell
	// them.
	Lookups bool
}

// Shape is what a span is called, by how many it follows.
type Shape string

const (
	// Stream follows one session, or one name.
	Stream Shape = "stream"
	// Quorum follows several.
	Quorum Shape = "quorum"
	// Forum follows everyone.
	Forum Shape = "forum"
)

// Shape says what the span is called. The same party given twice is one.
func (span Span) Shape() Shape {
	parties := map[Who]bool{}
	for _, who := range span.Who {
		parties[who] = true
	}
	switch len(parties) {
	case 0:
		return Forum
	case 1:
		return Stream
	}
	return Quorum
}
