package recall

import (
	"context"
	"fmt"
	"slices"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/search/segment"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// News is what came after an event.
type News struct {
	// Events are the first of them, in the order they were stored.
	Events []store.Stored
	// More says there are others after those.
	More bool
	// Last is where to go on from: the last of those given when there are
	// more, and otherwise the highest id that had been read.
	Last int64
}

// Since gives the events that match a query and were stored after one, in
// that order. Ids rise as events are stored, so a reader that asks again
// from where it got to misses nothing, however late an event was read.
//
// An id past the last read is of a store since made again, and then all the
// span takes in is given.
func (r *Recall) Since(
	ctx context.Context, query string, after int64, span stream.Span,
	most int,
) (news News, err error) {
	ctx, m := measure.Begin(ctx, "recall.since")
	defer m.End(&err)
	done, err := r.turn(ctx)
	if err != nil {
		return News{}, err
	}
	defer done()
	r.searching.Add(1)
	defer r.searching.Add(-1)
	ids, last, err := r.after(query, after, span)
	if err != nil {
		return News{}, err
	}
	news = News{Last: last}
	if len(ids) > most {
		ids = ids[:most]
		news.Last, news.More = ids[most-1], true
	}
	news.Events, err = r.store.Get(ctx, ids)
	if unread(err) {
		news.Events, err = r.singly(ctx, ids)
	}
	if err != nil {
		return News{}, fmt.Errorf("recall: since: %w", err)
	}
	return news, nil
}

// after lists the ids of the matches past one, lowest first, and says how
// far had been read.
func (r *Recall) after(
	query string, past int64, span stream.Span,
) (ids []int64, last int64, err error) {
	st := r.snapshot(query)
	defer st.release()
	r.walking()
	if past > st.last {
		past = 0
	}
	w := &walk{st: st, lookups: span.Lookups, takes: st.sieve(span)}
	for _, p := range st.pieces {
		w.parts = append(w.parts, p.part)
	}
	err = segment.Guard(func() error {
		return w.matches(func(m *search.Match, _ note) {
			id := m.ID
			if m.Part != search.InMemory {
				id = st.pieces[m.Part].segment().ID(m.Number)
			}
			if id > past {
				ids = append(ids, id)
			}
		})
	})
	slices.Sort(ids)
	return ids, st.last, r.faulted(err)
}

// NameOf is what the session with a key is called now, or empty.
func (r *Recall) NameOf(session string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, s := range r.cur.roster.seats {
		if s.Key == session {
			return s.Called
		}
	}
	return ""
}
