// Package generate makes up streams of events, with the answers to
// questions about them, so that karl can be tested with no data files.
//
// The same Plan is the same stream on every run. Each event is drawn from
// its own seeded source, so a stream is made as it is read and not held.
//
// The events are vulture's, as karl's readers would give them, and all
// in them is invented. A fork aside, sessions share no events.
package generate

import (
	"time"

	"github.com/the-vorrh/karl/stream"
)

const (
	// defaultNames is how many named agents a Plan has if it does not say.
	defaultNames = 3
	// minNames is the fewest, which is what a team takes.
	minNames = 3
	// maxNames is the most, which is how many names there are to give.
	maxNames = 24
	// defaultSessions is how many sessions a Plan has if it does not say.
	defaultSessions = 12
	// defaultEvents is how many events a Plan has if it does not say.
	defaultEvents = 600
	// minPerSession is the fewest events a session holds, which is enough
	// for every kind of event.
	minPerSession = blockSize * fixedBlocks
	// defaultLength is the time covered when one end or neither is given.
	defaultLength = 180 * 24 * time.Hour
	// minLength is the least time covered.
	minLength = 24 * time.Hour
)

// defaultFrom is where a stream begins when neither end is given.
var defaultFrom = time.Date(2031, 3, 1, 0, 0, 0, 0, time.UTC)

// Plan says what to make. A zero, or anything below zero, takes a default,
// and a number too small to hold one of everything is raised.
type Plan struct {
	// Seed picks the stream. Zero is a seed like any other.
	Seed uint64
	// From is the first moment an event may have. When neither end is
	// given it is 1 March 2031, and with To alone it is 180 days before.
	From time.Time
	// To is the first moment after the last. It is 180 days after From if
	// not given, and at least a day after it.
	To time.Time
	// Names is how many named agents there are: 3, and from 3 to 24.
	Names int
	// Sessions is how many sessions there are: 12, and at least twice
	// Names and five more.
	Sessions int
	// Events is how many events the sessions hold between them, names and
	// records apart and a fork's shared ones counted in each: 600, and at
	// least 24 a session.
	Events int
	// Delivered is how many messages each session is sent in the middle of
	// its work, apart from its Events: none unless asked.
	Delivered int
	// Also has sources of the caller's own, given after the made ones as
	// they are. No question is about them.
	Also []stream.Source
}

// filled is the plan with its defaults and limits applied. Times are held
// in UTC, to the millisecond.
func (p Plan) filled() Plan {
	p.From, p.To = window(p.From, p.To)
	p.Names = min(max(or(p.Names, defaultNames), minNames), maxNames)
	p.Sessions = max(or(p.Sessions, defaultSessions), 2*p.Names+extraRoles)
	p.Events = max(or(p.Events, defaultEvents), minPerSession*p.Sessions)
	return p
}

// or is n, or the default when n is not above zero.
func or(n, byDefault int) int {
	if n <= 0 {
		return byDefault
	}
	return n
}

// window settles the two ends of a plan.
func window(from, to time.Time) (time.Time, time.Time) {
	switch {
	case from.IsZero() && to.IsZero():
		from = defaultFrom
	case from.IsZero():
		from = to.Add(-defaultLength)
	}
	if to.IsZero() {
		to = from.Add(defaultLength)
	}
	cut := from.UTC().Truncate(time.Millisecond)
	if cut.Before(from) {
		cut = cut.Add(time.Millisecond)
	}
	end := to.UTC().Truncate(time.Millisecond)
	if end.Sub(cut) < minLength {
		end = cut.Add(minLength)
	}
	return cut, end
}
