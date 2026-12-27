package wake

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

//go:generate -command mock go tool mockgen -package wakemock
//go:generate mock -destination wakemock/store.go . Store

// Store is what the page is made from, which *store.Store has.
type Store interface {
	Housed(ctx context.Context, projects ...string) (
		[]store.Housed, error)
	Latest(ctx context.Context, span stream.Span, limit int) (
		[]store.Stored, store.Tally, error)
}

// Ask is what page is wanted.
type Ask struct {
	// Projects are where the agent's sessions are, as its harness names
	// them: its home, and any home it had before.
	Projects []string
	// Session is the harness's id of the one waking, or empty.
	Session string
	// Same says the session waking is the one to tell of, as after a
	// compaction. Otherwise it is the last one before it.
	Same bool
	// Person is what the person is called, or empty.
	Person string
	// Zone is whose times are given.
	Zone *time.Location
}

// ErrNone is given when there is no session to tell of.
var ErrNone = errors.New("no earlier session here")

// looked is how many turns and calls back the page looks.
const looked = 1500

// Page writes the page.
func Page(ctx context.Context, s Store, ask Ask) (string, error) {
	housed, err := s.Housed(ctx, ask.Projects...)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(housed, func(h store.Housed) bool {
		return (h.Native == ask.Session) == ask.Same
	})
	if i < 0 {
		return "", ErrNone
	}
	got, _, err := s.Latest(ctx, stream.Span{Kinds: kinds(),
		Who: []stream.Who{{Session: housed[i].Key}}}, looked)
	if err != nil {
		return "", err
	}
	p := page{ask: ask, of: housed[i], full: len(got) == looked}
	p.others = slices.Delete(housed, i, i+1)
	for _, e := range got {
		p.take(e)
	}
	return p.write(), nil
}

// kinds are every kind of turn, and calls. Results are left in the store.
func kinds() []stream.Kind {
	got := []stream.Kind{stream.Call}
	for n := range vulturev1.TurnKind_name {
		got = append(got, stream.Turn(vulturev1.TurnKind(n)))
	}
	slices.Sort(got)
	return got
}

// page is what goes on it, each list newest first.
type page struct {
	ask    Ask
	of     store.Housed
	others []store.Housed
	// full says the page looked back no further than it may.
	full bool
	// said are the person's turns, and last the agent's last with words.
	said []store.Stored
	last *store.Stored
	// files are the paths written, and wrote how often each was.
	files []string
	wrote map[string]int
}

// take puts an event where it goes. They come newest first.
func (p *page) take(e store.Stored) {
	if e.Event.HasCall() {
		p.call(e.Event.GetCall())
		return
	}
	if words(e) == "" {
		return
	}
	switch stream.Sent(stream.Said(e.Event), false) {
	case stream.Person:
		p.said = append(p.said, e)
	case stream.Agent:
		// An agent's message to this one has another role.
		role := e.Event.GetTurn().GetRole()
		if p.last == nil && role == vulturev1.Role_ROLE_ASSISTANT {
			p.last = &e
		}
	}
}

// words are a turn's.
func words(e store.Stored) string {
	return strings.TrimSpace(
		strings.Join(e.Event.GetTurn().GetTexts(), "\n"))
}

// waits reports whether the person spoke after the agent last did.
func (p *page) waits() bool {
	return len(p.said) > 0 &&
		(p.last == nil || p.said[0].Time.After(p.last.Time))
}

// when is a time as the page gives it.
func (p *page) when(at time.Time) string {
	if at.IsZero() {
		return "undated"
	}
	return at.In(p.ask.Zone).Format("2006-01-02 15:04")
}

// name is a session's id, short, and its name.
func name(h store.Housed) string {
	id := h.Native[:min(len(h.Native), 8)]
	if h.Called == "" {
		return id
	}
	return fmt.Sprintf("%s %q", id, h.Called)
}
