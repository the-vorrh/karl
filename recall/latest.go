package recall

import (
	"context"
	"fmt"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// perMoment is how many events are read for each moment asked for, since a
// busy session puts many in one.
const perMoment = 20

// latest answers an empty query with the newest moments of a span, as the
// store has it now. Unless the span says which kinds, they are those that
// are searched.
//
// Moments counts those among the events read, and Total all in the span.
func (r *Recall) latest(
	ctx context.Context, span stream.Span, limit int,
) (Answer, error) {
	if len(span.Kinds) == 0 {
		span.Kinds = searched
	}
	events := min(max(limit, 0)*perMoment, batchSize)
	done := measure.Stage(ctx, "get")
	got, tally, lookups, err := r.newestShown(ctx, span, events)
	done()
	gone, err := lost(err)
	if err != nil {
		return Answer{}, fmt.Errorf("recall: latest: %w", err)
	}
	answer := Answer{Damaged: len(gone), Lookups: lookups}
	for _, month := range tally.Months {
		answer.Total += month.N
	}
	done = measure.Stage(ctx, "group")
	accounted := answer.newest(got, limit)
	done()
	if accounted < answer.Total {
		answer.Tally = tally
	}
	done = measure.Stage(ctx, "snippet")
	answer.quote()
	done()
	return answer, nil
}

// quote gives each line its words.
func (a *Answer) quote() {
	for i := range a.Found {
		f := &a.Found[i]
		f.Snippet = Snippet(f.Event, nil, snippetBytes)
	}
}

// newest groups events, newest first, into moments and gives the first
// limit of them. It returns how many events those account for.
func (a *Answer) newest(got []store.Stored, limit int) (events int) {
	st := newState(0)
	newestFirst := make([]member, len(got))
	byID := make(map[int64]store.Stored, len(got))
	for i, s := range got {
		st.note(s)
		newestFirst[i], byID[s.ID] = member{s.ID, i, st.docs[s.ID]}, s
	}
	all := moments(newestFirst)
	a.Moments = len(all)
	for _, group := range fold(all) {
		if len(a.Found) >= limit {
			break
		}
		f := shown(byID[group[0][0].id], group)
		if n := st.docs[f.ID].session; n >= 0 {
			f.Session = st.sessions[n]
		}
		a.Found = append(a.Found, f)
		for _, m := range group {
			events += len(m)
		}
	}
	return events
}

// each gives every document of a segment that is not dead.
func (p *piece) each(do func(id int64, n note)) {
	for i := range p.segment().Len() {
		if !p.part.Dead(i) {
			do(p.segment().ID(i), p.note(i))
		}
	}
}

// singly reads events one at a time, passing over those gone or damaged.
func (r *Recall) singly(
	ctx context.Context, ids []int64,
) ([]store.Stored, error) {
	var got []store.Stored
	for _, id := range ids {
		one, err := r.store.Get(ctx, []int64{id})
		if err != nil && !unread(err) {
			return nil, err
		}
		got = append(got, one...)
	}
	return got, nil
}

// shown is a Found for a group of moments, from the first and that one's
// best.
func shown(s store.Stored, group []moment) Found {
	first, last := group[0].bounds()
	f := Found{Stored: s, Matches: len(group[0]),
		Repeats: len(group) - 1, First: first, Last: last}
	f.echoes(group)
	return f
}

// lastSaid answers an empty query for some speakers' words with their
// newest moments. The store does not know who said what, so they are found
// in the index, as of the last follow.
func (r *Recall) lastSaid(
	ctx context.Context, span stream.Span, limit int,
) (Answer, error) {
	done, err := r.turn(ctx)
	if err != nil {
		return Answer{}, err
	}
	defer done()
	r.searching.Add(1)
	defer r.searching.Add(-1)
	heard, err := r.said(ctx, span,
		min(max(limit, 0)*perMoment, batchSize))
	if err != nil {
		return Answer{}, fmt.Errorf("recall: latest: %w", err)
	}
	return r.quoted(ctx, heard, limit)
}

// quoted reads the newest turns heard, and answers with their moments.
func (r *Recall) quoted(
	ctx context.Context, heard newestSaid, limit int,
) (Answer, error) {
	ids := make([]int64, len(heard.top))
	for i, one := range heard.top {
		ids[i] = one.id
	}
	done := measure.Stage(ctx, "get")
	got, err := r.store.Get(ctx, ids)
	done()
	if unread(err) {
		got, err = r.singly(ctx, ids)
	}
	if err != nil {
		return Answer{}, fmt.Errorf("recall: latest: %w", err)
	}
	answer := heard.Answer
	if answer.newest(got, limit) < answer.Total {
		answer.Tally = heard.tally
	}
	answer.quote()
	return answer, nil
}
