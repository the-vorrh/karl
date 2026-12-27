package tool

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/store"
)

// moreMost is room kept for the line that says how to get the next part.
const moreMost = 320

// page writes events from where the pull starts until the part is full,
// and says how to get the next.
func (p *pulling) page(ctx context.Context) (string, error) {
	i := slices.IndexFunc(p.events, func(s store.Stored) bool {
		return strings.HasPrefix(s.Ref, p.from.ref)
	})
	i, offset := max(i, 0), p.from.offset
	var out strings.Builder
	if p.from.ref == "" {
		out.WriteString(p.lead)
	} else {
		p.lead = ""
	}
	for ; ; i++ {
		s, found, err := p.event(ctx, i)
		if err != nil || !found {
			for _, line := range damaged(p.lost) {
				out.WriteString(line + "\n")
			}
			return strings.TrimSuffix(out.String(), "\n"), err
		}
		if stop, next, left := p.write(&out, s, offset); stop {
			for _, line := range damaged(p.lost) {
				out.WriteString(line + "\n")
			}
			return out.String() + p.further(s, next, left), nil
		}
		offset = 0
	}
}

// event is the i'th of the run, reading further when it has to.
func (p *pulling) event(
	ctx context.Context, i int,
) (store.Stored, bool, error) {
	for i >= len(p.events) {
		if p.more == nil {
			return store.Stored{}, false, nil
		}
		next, err := p.more(ctx, p.events[len(p.events)-1])
		if err != nil || len(next) == 0 {
			return store.Stored{}, false, err
		}
		p.events = append(p.events, next...)
	}
	return p.events[i], true, nil
}

// write adds one event from a byte of its words, as far as there is room.
// It says whether the part is full, and if so where to go on and how much
// of the event is left. One that does not fit what remains of a part is
// put whole into the next.
func (p *pulling) write(
	out *strings.Builder, s store.Stored, from int,
) (stop bool, next, left int) {
	mark := ""
	if s.ID == p.target && p.q.req.Around+p.q.req.Topic > 0 {
		mark = "> "
	}
	head, text := p.q.header(s, mark), body(s.Event, p.q.req.All)
	from = boundary(text, from)
	room := pullMost - moreMost - out.Len() - len(head)
	marked, used := take(text[from:], room)
	left = len(text) - from - used
	if out.Len() > len(p.lead) && (left > 0 || room < 0) {
		return true, from, len(text) - from
	}
	out.WriteString(head + marked)
	return left > 0, from + used, left
}

// further is the line that says how to get the next part.
func (p *pulling) further(s store.Stored, from, left int) string {
	// A cite alone starts at the beginning, so a later start says so.
	next := short(s)
	if p.thing != next || from == 0 {
		next = p.thing + "@" + next
	}
	if from > 0 {
		next = fmt.Sprintf("%s+%d", next, from)
	}
	ask := `{"pull":` + quoted(next)
	if p.q.req.All {
		ask += `,"all":true`
	}
	if p.q.req.Around > 0 {
		ask += fmt.Sprintf(`,"around":%d`, p.q.req.Around)
	}
	if p.q.req.Topic > 0 {
		ask += fmt.Sprintf(`,"topic":%d`, p.q.req.Topic)
	}
	what := "more"
	if from > 0 {
		what = fmt.Sprintf("%d bytes of this event left", left)
	}
	return what + ": " + ask + "}"
}
