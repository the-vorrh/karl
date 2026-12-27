// Package stream is what karl adds around vulture's events: a key that
// names an event wherever it is read, its place in a session, the medium it
// came by, and the spans that pick events out. What happened is vulture's
// to say, and is kept as vulture says it.
package stream

import (
	"iter"
	"time"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// Session is where events happen: one conversation, on one platform.
type Session struct {
	// Key names the session for good, and is unique across platforms.
	Key string
	// Platform is where it ran, as claude, codex or chatgpt.
	Platform string
	// About is what vulture knows of it: its id, the session that started
	// it, its title, where it ran. A session with a parent is a subagent.
	About *vulturev1.Session
}

// Item is one event read from a session, at its place there.
type Item struct {
	// Key names the event for good. The same event read twice, or read
	// from a fork's copy of it, has the same key.
	Key string
	// Time is when it happened, or zero when not recorded. It is apart
	// from the event because some of vulture's events carry no time, and
	// the reader knows the one on their line.
	Time time.Time
	// Medium is how it came, as vendetta or irc. Empty is the harness.
	Medium string
	// Position orders the items of one session, from one.
	Position int64
	// Event is what happened. Its cite says where the original is.
	Event *vulturev1.Event
}

// Source is a session to read, and its items in order. Items can be read
// more than once, each time from the start.
type Source struct {
	// Origin is where this copy is read from, such as a path. A session
	// kept in two places is two sources, each with its own Stamp.
	Origin string
	// Session is the one being read.
	Session Session
	// Stamp changes whenever the original does, and is cheap to make. It
	// is taken before the original is read, so that a change made while
	// reading is seen next time. Empty means always read it.
	Stamp string
	// Whole says that the items are all the session holds, so what was
	// stored before and is not among them is gone. Otherwise a session
	// only grows.
	Whole bool
	// ReadOn, when set, reads what is new since the last read, where
	// Items reads all. It is for a source that is only added to.
	ReadOn ReadOn
	// Items are the events, in order.
	Items iter.Seq2[Item, error]
	// Account, when set, says what became of the source's units, once
	// Items has been ranged over to its end.
	Account func() Account
}
