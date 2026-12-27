package tool

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture/cite"
)

const (
	// sessionPage is how many events of a session are read at a step.
	sessionPage = 100
	// aroundMost is the most neighbours either side that are read.
	aroundMost = 200
	// partnerReach is how far from a call its result is looked for.
	partnerReach = 10
)

// cursor is where a pull has got to: an event, and a byte of its words.
type cursor struct {
	// ref is the start of the event's ref, or empty for the beginning.
	ref string
	// offset is the byte of its words to go on from.
	offset int
}

// pulling is a run of events being given a page at a time.
type pulling struct {
	q *question
	// thing is what was asked for, without where to start.
	thing string
	// from is where to start.
	from cursor
	// bare says the thing was a cite without its #, or else an id.
	bare bool
	// events are those read so far.
	events []store.Stored
	// target is the id of the one asked for, or zero.
	target int64
	// lead is a line said before the first part, about the whole.
	lead string
	// lost counts events that could not be read.
	lost int
	// more reads the events after the last, when there may be some.
	more func(context.Context, store.Stored) ([]store.Stored, error)
}

// pull gives what was asked for, whole, a page at a time.
func (q *question) pull(ctx context.Context) (string, error) {
	p := parsePull(q.req.Pull)
	p.q = q
	if err := p.gather(ctx); err != nil {
		return "", err
	}
	if len(p.events) == 0 {
		return "", refuse("nothing at %q", label(p.thing, 80))
	}
	return p.page(ctx)
}

// parsePull splits what was asked from where to start in it, as in
// "#1f2e@#3a4b+900" or, within the event asked for, "#1f2e+900". A cite
// with neither starts at the beginning, which may be before the event.
func parsePull(text string) pulling {
	thing, tail, found := strings.Cut(strings.TrimSpace(text), "@")
	p := pulling{thing: thing}
	if citeless(thing) {
		thing, p.bare = "#"+thing, true
		p.thing = thing
	}
	if found {
		p.from = parseCursor(tail)
	} else if strings.HasPrefix(thing, "#") {
		at := parseCursor(thing)
		p.thing = "#" + at.ref
		if strings.Contains(thing, "+") {
			p.from = at
		}
	}
	return p
}

// parseCursor reads an event's cite and the byte to go on from.
func parseCursor(text string) cursor {
	ref, at, _ := strings.Cut(strings.TrimPrefix(text, "#"), "+")
	offset, err := strconv.Atoi(at)
	if err != nil || offset < 0 {
		offset = 0
	}
	return cursor{ref, offset}
}

// gather reads the events a pull is of: one by its cite, those on a line
// of a transcript, or a whole session.
func (p *pulling) gather(ctx context.Context) error {
	if name, found := strings.CutPrefix(p.thing, "#"); found {
		err := p.byRef(ctx, name)
		if _, unknown := err.(refusal); !unknown || !p.bare {
			return err
		}
		// It may be a session's id after all.
		p.thing = name
		return p.session(ctx)
	}
	ref, err := cite.Parse(p.thing)
	if err != nil {
		return p.session(ctx)
	}
	got, err := p.q.karl.Store.Cited(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return p.session(ctx)
	}
	if err := p.note(err); err != nil {
		return err
	}
	if len(got) == 0 {
		return store.ErrDamaged
	}
	p.events = got
	return p.widen(ctx)
}

// note counts the damaged events an error from the store names, and gives
// back any other error.
func (p *pulling) note(err error) error {
	n, err := lostIn(err)
	p.lost += n
	return err
}

// lookUp finds the one event whose ref begins so.
func (q *question) lookUp(
	ctx context.Context, name string,
) (store.Stored, error) {
	var none store.Stored
	if _, err := hex.DecodeString(name + name); err != nil || name == "" ||
		name != strings.ToLower(name) {
		return none, refuse("%q is not a cite", label(name, 40))
	}
	got, err := q.karl.Store.Refs(ctx, name, 4)
	lost, err := lostIn(err)
	if err != nil {
		return none, err
	}
	switch {
	case len(got) == 1 && lost == 0:
		return got[0], nil
	case len(got) == 0 && lost > 0:
		return none, store.ErrDamaged
	case len(got) == 0:
		const gone = "no event #%s: it may have been read anew. " +
			"find it again"
		return none, refuse(gone, label(name, 40))
	}
	var longer []string
	for _, s := range got[:min(3, len(got))] {
		longer = append(longer, "#"+s.Ref+" "+q.date(s.Time))
	}
	return none, refuse("more than one event begins #%s: %s", name,
		strings.Join(longer, ", "))
}

// byRef takes the event a cite names, and what goes with it.
func (p *pulling) byRef(ctx context.Context, name string) error {
	s, err := p.q.lookUp(ctx, name)
	if err != nil {
		return err
	}
	p.events = []store.Stored{s}
	return p.widen(ctx)
}

// widen adds the neighbours asked for, or else the call's result or the
// result's call.
func (p *pulling) widen(ctx context.Context) error {
	first := p.events[0]
	p.target = first.ID
	if p.q.req.Topic > 0 {
		return p.talk(ctx, first)
	}
	reach := min(p.q.req.Around, aroundMost)
	if reach == 0 {
		if len(p.events) > 1 || !paired(first) {
			return nil
		}
		reach = partnerReach
	}
	near, err := p.q.karl.Store.Around(ctx, first.ID, reach)
	if err := p.note(err); err != nil {
		return err
	}
	if p.q.req.Around == 0 {
		near = withPartner(first, near)
	}
	p.events = near
	return nil
}

// paired reports whether an event is a call or a result that names the
// other.
func paired(s store.Stored) bool {
	return s.Event.GetCall().GetId() != "" ||
		s.Event.GetResult().GetCallId() != ""
}

// withPartner is a call with its result, or a result with its call, when
// one is among the events near.
func withPartner(
	s store.Stored, near []store.Stored,
) []store.Stored {
	if id := s.Event.GetCall().GetId(); id != "" {
		for _, n := range near {
			if n.Event.GetResult().GetCallId() == id {
				return []store.Stored{s, n}
			}
		}
	}
	if id := s.Event.GetResult().GetCallId(); id != "" {
		for _, n := range near {
			if n.Event.GetCall().GetId() == id {
				return []store.Stored{n, s}
			}
		}
	}
	return []store.Stored{s}
}

// session starts a walk of one session, in the order of its events.
func (p *pulling) session(ctx context.Context) error {
	if p.q.req.Topic > 0 {
		return refuse("topic is of a cite, not of a session")
	}
	// An id that means no session is left as it is, and finds nothing.
	key, err := p.q.identified(ctx, p.thing)
	if err != nil {
		return err
	}
	key = cmp.Or(key, p.thing)
	p.thing = key
	p.more = func(
		ctx context.Context, last store.Stored,
	) ([]store.Stored, error) {
		got, err := p.q.after(ctx, key, last)
		return got, p.note(err)
	}
	if p.from.ref != "" {
		start, err := p.q.lookUp(ctx, p.from.ref)
		p.events = []store.Stored{start}
		return err
	}
	span := stream.Span{Who: []stream.Who{{Session: key}}}
	got, err := p.q.karl.Store.Span(ctx, span, sessionPage)
	p.events = got
	return p.note(err)
}

// position is where a session holds an event, or zero when it does not.
func position(s store.Stored, key string) int64 {
	for _, h := range s.Held {
		if h.Session.Key == key {
			return h.Position
		}
	}
	return 0
}

// after is the events of a session that follow one, as many as a step.
// Those it could not read come back in the error.
func (q *question) after(
	ctx context.Context, key string, last store.Stored,
) ([]store.Stored, error) {
	near, lost := q.karl.Store.Around(ctx, last.ID, sessionPage)
	if _, err := lostIn(lost); err != nil {
		return nil, err
	}
	at := position(last, key)
	near = slices.DeleteFunc(near, func(s store.Stored) bool {
		return position(s, key) <= at
	})
	slices.SortFunc(near, func(a, b store.Stored) int {
		return int(position(a, key) - position(b, key))
	})
	return near, lost
}
