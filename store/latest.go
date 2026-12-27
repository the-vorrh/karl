package store

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// tallySelect counts a span's events in the database, since there can be
// too many to send here. It gives one row for each combination of month and
// holders' labels, with how many events have it.
const tallySelect = `
SELECT month, names, platforms, count(*) FROM (
	SELECT coalesce(to_char(at AT TIME ZONE 'UTC', 'YYYY-MM'), '') AS month,
		array_agg(s.called) AS names, array_agg(s.platform) AS platforms
	FROM events JOIN places p ON p.event = id
	JOIN sessions s ON s.sid = p.sid
	WHERE %s GROUP BY id) AS each
GROUP BY month, names, platforms`

// Latest returns the last limit timed events of a span, newest first, which
// is the order of Span backwards. The tally is of all that the span takes
// in, not only what is returned, and comes from counts that are kept.
//
// The counts also say how far back the limit reaches, and nothing older is
// read for the events returned.
func (s *Store) Latest(
	ctx context.Context, span stream.Span, limit int,
) (got []Stored, tally Tally, err error) {
	ctx, m := measure.Begin(ctx, "store.latest")
	defer m.End(&err)
	noteSpan(ctx, span)
	var lost error
	err = s.view(ctx, func(tx pgx.Tx) error {
		got, tally, lost, err = s.latest(ctx, tx, span, max(limit, 0))
		return err
	})
	if err != nil {
		return nil, Tally{}, fmt.Errorf("store: latest: %w", err)
	}
	if lost != nil {
		err = fmt.Errorf("store: latest: %w", lost)
	}
	return got, tally, err
}

// latest is the body of Latest, inside its transaction. lost is what of the
// events could not be read, which leaves the rest good.
func (s *Store) latest(
	ctx context.Context, tx pgx.Tx, span stream.Span, limit int,
) (got []Stored, tally Tally, lost, err error) {
	sc, err := follow(ctx, tx, span)
	if err != nil {
		return nil, Tally{}, nil, err
	}
	r, err := sc.reckon(ctx, tx, span)
	if err != nil {
		return nil, Tally{}, nil, err
	}
	near, err := sc.narrowed(ctx, tx, span, r, limit)
	if err != nil {
		return nil, Tally{}, nil, err
	}
	sql, args := sc.latestQuery(near, limit)
	got, lost = s.find(ctx, tx, sql, args...)
	if lost != nil && !partial(lost) {
		return nil, Tally{}, nil, lost
	}
	tally, err = sc.tally(ctx, tx, span, r)
	return got, tally, lost, err
}

// narrowed is the span that the events returned are looked for in: the one
// asked, cut to the times the limit reaches. A span read by position is
// left alone, since its order is not that of the times.
//
// The end is cut only when the span has none. A span with an end may have
// events in its last part day, which the counts do not show.
func (sc scope) narrowed(
	ctx context.Context, tx pgx.Tx, span stream.Span, r reckoning,
	limit int,
) (stream.Span, error) {
	if sc.byPosition(span) || limit == 0 {
		return span, nil
	}
	from, to, err := sc.reach(ctx, tx, r, limit)
	if from.After(span.From) {
		span.From = from
	}
	if span.To.IsZero() {
		span.To = to
	}
	return span, err
}

// tallyQuery is the select that counts a span.
func (sc scope) tallyQuery(span stream.Span) (string, []any) {
	c := sc.holders(span.From, span.To, "s.parent = ''")
	sql := fmt.Sprintf(tallySelect, strings.Join(c.where, " AND "))
	return sql, c.args
}

// readTally adds a span's events to a tally by reading them, which is for
// the ends of a span that the counts do not reach.
func (sc scope) readTally(
	ctx context.Context, tx pgx.Tx, span stream.Span, t *tallying,
) error {
	sql, args := sc.tallyQuery(span)
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	var month string
	var names, places [][]byte
	var n int
	row := []any{&month, &names, &places, &n}
	_, err = pgx.ForEachRow(rows, row, func() error {
		t.months[month] += n
		t.who.each(names, n)
		t.platforms.each(places, n)
		return nil
	})
	return err
}

// each counts n events under each different one of the values.
func (c counter) each(values [][]byte, n int) {
	for i, v := range values {
		same := func(other []byte) bool { return bytes.Equal(other, v) }
		if !slices.ContainsFunc(values[:i], same) {
			c[string(v)] += n
		}
	}
}
