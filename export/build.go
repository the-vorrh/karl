package export

// Making one session a conversation: its messages in a line, and each
// result under the call it answers, which is the one way the format ties
// them.

import (
	"slices"
	"time"

	"github.com/the-vorrh/karl/store"
)

// item is one message on its way into the line. One with no message is an
// empty node, which keeps what follows from being tied to what is above.
type item struct {
	m *message
	// id is the node's.
	id string
	// call is the call's id when the message is a call, and answers the id
	// of the call a result answers.
	call, answers string
}

// build makes a session's events into the line of a conversation, and says
// what is said of it. There is none when none of them can be written.
func (x *writer) build(
	key string, events []store.Stored,
) (conversation, bool) {
	x.renew()
	clear(x.items)
	x.items = x.items[:0]
	for _, s := range events {
		if c := s.Event.GetCall(); c != nil {
			x.tools[c.GetId()] = c.GetTool()
		}
	}
	for _, s := range events {
		x.take(s)
	}
	if len(x.items) == 0 {
		return conversation{}, false
	}
	c := described(key, events, x.counts)
	x.items = pair(x.items, x.counts)
	x.counts.Messages += spoken(x.items)
	c.timed(events)
	return c, true
}

// take adds the messages of one event to the line.
func (x *writer) take(s store.Stored) {
	said := x.messages(s)
	if len(said) == 0 {
		return
	}
	for _, m := range said {
		x.items = append(x.items, item{m: m, id: m.ID})
	}
	x.counts.Events++
	if s.Medium != "" {
		x.counts.left(leftMedium)
	}
	last := &x.items[len(x.items)-1]
	if c := s.Event.GetCall(); c != nil {
		last.call = c.GetId()
	}
	if r := s.Event.GetResult(); r != nil {
		last.answers = r.GetCallId()
		if last.answers == "" {
			last.answers = "?"
		}
	}
}

// held is what the session says of itself, as one of its events has it.
func held(key string, events []store.Stored) store.Held {
	for _, s := range events {
		for _, h := range s.Held {
			if h.Session.Key == key {
				return h
			}
		}
	}
	return store.Held{}
}

// described is what is said of the session, with no times yet.
func described(
	key string, events []store.Stored, counts *Counts,
) conversation {
	h := held(key, events)
	about := h.Session.About
	id := about.GetId()
	if id == "" {
		id = key
	}
	if about.GetParentSession() != "" {
		counts.left(leftParent)
	}
	counts.left(leftPlatform)
	title := h.Title
	if title == "" {
		title = about.GetTitle()
	}
	return conversation{ID: id, Also: id, Title: title,
		Created: seconds(time.Time{}), Updated: seconds(time.Time{})}
}

// timed gives the conversation the first and last times of its events.
func (c *conversation) timed(events []store.Stored) {
	var first, last time.Time
	for _, s := range events {
		at := s.Time
		if at.IsZero() {
			continue
		}
		if first.IsZero() || at.Before(first) {
			first = at
		}
		if last.IsZero() || at.After(last) {
			last = at
		}
	}
	c.Created, c.Updated = seconds(first), seconds(last)
}

// spoken counts the messages among the items.
func spoken(items []item) int {
	n := 0
	for _, it := range items {
		if it.m != nil {
			n++
		}
	}
	return n
}

// pair puts each result under its call. Calls made together are answered
// one after another, so a result moves up past them to follow its own.
func pair(items []item, counts *Counts) []item {
	for i := 0; i < len(items); i++ {
		it := items[i]
		if it.answers == "" {
			continue
		}
		at := answered(items[:i], it.answers)
		switch {
		case at >= 0:
			counts.moved(items[at+1 : i])
			// A second result follows the first, not the call.
			if items[at].call != it.answers {
				counts.changed(changedUntied)
			}
			rest := slices.Delete(items, i, i+1)
			items = slices.Insert(rest, at+1, it)
		default:
			counts.changed(changedUntied)
			if i > 0 && items[i-1].call != "" {
				apart := item{id: idOf(it.id + "/apart")}
				items = slices.Insert(items, i, apart)
				i++
			}
		}
	}
	return items
}

// moved counts a result that did not already follow its call, and whether
// it passed something said while the tool ran.
func (c *Counts) moved(past []item) {
	if len(past) == 0 {
		return
	}
	c.changed(changedMoved)
	if slices.ContainsFunc(past, item.said) {
		c.changed(changedSaid)
	}
}

// said reports a message that is neither a call nor a result, or the empty
// node, which is nothing said.
func (it item) said() bool {
	return it.m != nil && it.call == "" && it.answers == ""
}

// bars reports what a result may not be moved above: anything of the
// model's own but its calls, and the empty node.
func (it item) bars() bool {
	if it.call != "" || it.answers != "" {
		return false
	}
	return it.m == nil || it.m.Author.Role == "assistant"
}

// answered finds where a result would join its call, among what is above
// it: the call, or the last result already under it. It is -1 when there is
// no such call, or the model has spoken since.
func answered(above []item, id string) int {
	for i := len(above) - 1; i >= 0; i-- {
		switch {
		case above[i].call == id:
			for i+1 < len(above) && above[i+1].answers == id {
				i++
			}
			return i
		case above[i].bars():
			return -1
		}
	}
	return -1
}
