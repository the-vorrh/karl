package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// found is what a tally needs of one event.
type found struct {
	// month is its year and month as one number, or zero when untimed.
	month int
	// sid is one followed session that holds it.
	sid int64
	// more are the others.
	more []int64
	// kept is set once it has been taken.
	kept bool
}

// label is what a tally counts a session under.
type label struct {
	// name is what the session is called now, or empty.
	name string
	// platform is where it ran.
	platform string
}

// counter counts events by the values they have.
type counter map[string]int

// tallies are the counts being made.
type tallies struct {
	// who counts by name.
	who counter
	// platforms counts by platform.
	platforms counter
	// months counts by numbered month.
	months map[int]int
}

// Among returns those of the ids that the span takes in, in the order given
// and each once, with a tally of them. An id that is not stored is passed
// over, since a search index can be a moment behind.
//
// An event counts once under each different name and platform of the
// followed sessions that hold it, and under the empty name for any of them
// that has none.
func (s *Store) Among(
	ctx context.Context, ids []int64, span stream.Span,
) (kept []int64, tally Tally, err error) {
	ctx, m := measure.Begin(ctx, "store.among")
	defer m.End(&err)
	noteSpan(ctx, span)
	measure.Add(ctx, "asked", int64(len(ids)))
	err = s.view(ctx, func(tx pgx.Tx) error {
		events, labels, err := lookUp(ctx, tx, ids, span)
		if err != nil {
			return err
		}
		defer measure.Stage(ctx, "count")()
		kept, tally = count(ids, events, labels)
		measure.Add(ctx, "rows", int64(len(kept)))
		return nil
	})
	if err != nil {
		return nil, Tally{}, fmt.Errorf("store: among: %w", err)
	}
	return kept, tally, nil
}

// amongSelect reads a row for each event asked about and each followed
// session that holds it, with what that session is counted under.
const amongSelect = `SELECT id, at, p.sid, s.called, s.platform
FROM unnest($%d::bigint[]) AS want (wanted)
JOIN events ON id = wanted
JOIN places p ON p.event = id
JOIN sessions s ON s.sid = p.sid
WHERE %s`

// lookUp finds which of the ids the span takes in, and every followed
// session that holds each of them.
func lookUp(
	ctx context.Context, tx pgx.Tx, ids []int64, span stream.Span,
) (map[int64]found, map[int64]label, error) {
	sc, err := follow(ctx, tx, span)
	if err != nil {
		return nil, nil, err
	}
	c := sc.holders(span.From, span.To, "s.parent = ''")
	wanted := slices.Compact(slices.Sorted(slices.Values(ids)))
	args := append(c.args, wanted)
	sql := fmt.Sprintf(amongSelect, len(args),
		strings.Join(c.where, " AND "))
	defer measure.Stage(ctx, "query")()
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, nil, err
	}
	return gather(rows, len(wanted))
}

// gather reads the rows of a look up, which has one for each holder. The
// label of a session is copied only the first time it is met.
func gather(
	rows pgx.Rows, size int,
) (map[int64]found, map[int64]label, error) {
	events := make(map[int64]found, size)
	labels := map[int64]label{}
	var id, sid int64
	var at pgtype.Timestamptz
	var name, platform pgtype.DriverBytes
	row := []any{&id, &at, &sid, &name, &platform}
	_, err := pgx.ForEachRow(rows, row, func() error {
		if _, met := labels[sid]; !met {
			labels[sid] = label{string(name), string(platform)}
		}
		events[id] = holder(events, id, sid, at)
		return nil
	})
	return events, labels, err
}

// holder is what is known of an event once one more holder is.
func holder(
	events map[int64]found, id, sid int64, at pgtype.Timestamptz,
) found {
	f, again := events[id]
	if again {
		f.more = append(f.more, sid)
	} else {
		f.sid, f.month = sid, monthOf(at)
	}
	return f
}

// monthOf numbers the month of a time in UTC, with zero for no time.
func monthOf(at pgtype.Timestamptz) int {
	if !at.Valid {
		return 0
	}
	year, month, _ := at.Time.UTC().Date()
	return year*12 + int(month) - 1
}

// monthName writes a numbered month as 2024-07.
func monthName(month int) string {
	if month == 0 {
		return ""
	}
	first := time.Month(month%12 + 1)
	day := time.Date(month/12, first, 1, 0, 0, 0, 0, time.UTC)
	return day.Format("2006-01")
}

// count takes the ids that were found, in order, and tallies them.
func count(
	ids []int64, events map[int64]found, labels map[int64]label,
) ([]int64, Tally) {
	var kept, holders []int64
	all := tallies{counter{}, counter{}, map[int]int{}}
	for _, id := range ids {
		f, ok := events[id]
		if !ok || f.kept {
			continue
		}
		f.kept = true
		events[id], kept = f, append(kept, id)
		holders = append(append(holders[:0], f.sid), f.more...)
		all.add(holders, labels)
		all.months[f.month]++
	}
	return kept, all.tally()
}

// add counts one event under what its holders are labelled.
func (t tallies) add(holders []int64, labels map[int64]label) {
	t.who.once(holders, func(sid int64) string { return labels[sid].name })
	t.platforms.once(holders, func(sid int64) string {
		return labels[sid].platform
	})
}

// once counts an event under each different value its holders have.
func (c counter) once(holders []int64, value func(int64) string) {
	for i, sid := range holders {
		v := value(sid)
		same := func(other int64) bool { return value(other) == v }
		if !slices.ContainsFunc(holders[:i], same) {
			c[v]++
		}
	}
}

// tally sorts the counts into their lists.
func (t tallies) tally() Tally {
	months := counter{}
	for month, n := range t.months {
		months[monthName(month)] = n
	}
	return Tally{
		Who:       t.who.sorted(),
		Months:    months.sorted(),
		Platforms: t.platforms.sorted(),
	}
}

// sorted is the counts, largest first and then by value.
func (c counter) sorted() []Count {
	var counts []Count
	for value, n := range c {
		counts = append(counts, Count{Value: value, N: n})
	}
	slices.SortFunc(counts, func(a, b Count) int {
		size := cmp.Compare(b.N, a.N)
		return cmp.Or(size, strings.Compare(a.Value, b.Value))
	})
	return counts
}
