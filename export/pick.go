package export

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// Pick says which sessions are written.
type Pick struct {
	// Names are agents or session ids, and Sessions are ids: see
	// store.Identify. With neither, every session is picked but the
	// subagents.
	Names, Sessions []string
	// From and To keep only sessions with an event between them, and each
	// session kept is written whole. A zero time does not limit.
	From, To time.Time
	// Subs also takes subagents, and theirs.
	Subs bool
}

// keys are the keys of the sessions picked, in order.
func (p Pick) keys(ctx context.Context, s Store) ([]string, error) {
	all, err := s.Standing(ctx)
	if err != nil {
		return nil, err
	}
	chosen, err := p.asked(ctx, s, all)
	if err != nil {
		return nil, err
	}
	if p.Subs {
		descend(all, chosen)
	}
	var keys []string
	for _, st := range all {
		if chosen[st.ID] {
			keys = append(keys, st.Key)
		}
	}
	slices.Sort(keys)
	return p.within(ctx, s, keys)
}

// asked marks the sessions asked for, and refuses a name or an id that no
// session has, so that a slip does not write an empty export.
func (p Pick) asked(ctx context.Context, s Store,
	all []store.Standing) (map[int64]bool, error) {
	chosen := map[int64]bool{}
	if len(p.Names)+len(p.Sessions) == 0 {
		// All of them means those whose parent is not held too.
		for _, st := range all {
			chosen[st.ID] = st.Parent == "" || p.Subs
		}
		return chosen, nil
	}
	var ids, missing []string
	for _, name := range p.Names {
		if !named(all, name, chosen) {
			ids = append(ids, name)
		}
	}
	for _, id := range append(ids, p.Sessions...) {
		found, err := identified(ctx, s, all, id, chosen)
		if err != nil {
			return nil, err
		}
		if !found {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("karl has no session %s",
			strings.Join(missing, ", "))
	}
	return chosen, nil
}

// named marks the sessions of an agent's name, and says whether there were
// any. A name means the agent's own sessions, as it does elsewhere.
func named(all []store.Standing, name string, chosen map[int64]bool) bool {
	found := false
	for _, st := range all {
		if st.Parent == "" && st.Called == name {
			chosen[st.ID], found = true, true
		}
	}
	return found
}

// identified marks the one session an id means, and says whether there was
// one. An id that means several is refused.
func identified(ctx context.Context, s Store, all []store.Standing,
	id string, chosen map[int64]bool) (bool, error) {
	got, err := s.Identify(ctx, id)
	if err != nil || len(got) == 0 {
		return false, err
	}
	if len(got) > 1 {
		const many = "several sessions are %q, so ask for one: %s"
		return false, fmt.Errorf(many, id,
			strings.Join(store.Apart(got), ", "))
	}
	i := slices.IndexFunc(all,
		func(st store.Standing) bool { return st.Key == got[0].Key })
	if i < 0 {
		return false, nil
	}
	chosen[all[i].ID] = true
	return true, nil
}

// descend marks the subagents of every session marked, and theirs.
func descend(all []store.Standing, chosen map[int64]bool) {
	of := func(st store.Standing, id string) string {
		return st.Platform + "\x00" + id
	}
	marked := map[string]bool{}
	for more := true; more; {
		more = false
		for _, st := range all {
			if chosen[st.ID] || st.Parent != "" &&
				marked[of(st, st.Parent)] {
				more = more || !marked[of(st, st.Native)]
				chosen[st.ID] = true
				marked[of(st, st.Native)] = true
			}
		}
	}
}

// within keeps the sessions with an event between the times asked.
func (p Pick) within(
	ctx context.Context, s Store, keys []string,
) ([]string, error) {
	if p.From.IsZero() && p.To.IsZero() {
		return keys, nil
	}
	var kept []string
	for _, key := range keys {
		got, err := s.Span(ctx, stream.Span{From: p.From, To: p.To,
			Who: []stream.Who{{Session: key}}}, 1)
		if err != nil && !damaged(err) {
			return nil, err
		}
		if len(got) > 0 || err != nil {
			kept = append(kept, key)
		}
	}
	return kept, nil
}
