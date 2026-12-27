package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// byKeyOrName is the sessions asked for by key, and those called by a name that
// are not subagents.
const byKeyOrName = `SELECT sid FROM sessions
WHERE key = ANY($1) OR (called = ANY($2) AND parent = '')`

// withSubs is the sessions asked for, and all that came from them. A union
// drops rows already found, so a loop of parents ends.
const withSubs = `
WITH RECURSIVE followed AS (
	SELECT sid, platform, native FROM sessions
	WHERE key = ANY($1) OR called = ANY($2)
	UNION
	SELECT c.sid, c.platform, c.native FROM followed f
	JOIN sessions c ON c.platform = f.platform AND c.parent = f.native
	WHERE c.parent <> '')
SELECT sid FROM followed`

// earliest and latest are the two ends of the order a span runs in.
const (
	earliest = `at, p.sid, p.position, id`
	latest   = `at DESC, p.sid DESC, p.position DESC, id DESC`
)

// scope is which sessions are followed, and which events are wanted.
type scope struct {
	// all is set when every session is followed.
	all bool
	// top is set when every session but the subagents is.
	top bool
	// sids are the sessions followed otherwise.
	sids []int64
	// kinds are the kinds wanted, or none for every kind.
	kinds []int32
	// roles are those whose turns are wanted, or none for every event.
	roles []int32
}

// conditions builds the where clause of a select and its arguments.
type conditions struct {
	// where are the clauses, all of which must hold.
	where []string
	// args are the values the clauses refer to.
	args []any
}

// add puts in a clause, writing each question mark as its argument.
func (c *conditions) add(clause string, arg any) {
	c.args = append(c.args, arg)
	number := "$" + strconv.Itoa(len(c.args))
	c.where = append(c.where, strings.ReplaceAll(clause, "?", number))
}

// oneOf asks that a column hold one of the values, or anything when there
// are none. One value is asked for by equality, so that an index on the
// column can give the events in time order.
func oneOf[T any](c *conditions, column string, values []T) {
	switch len(values) {
	case 0:
	case 1:
		c.add(column+" = ?", values[0])
	default:
		c.add(column+" = ANY(?)", values)
	}
}

// query selects events in order, each joined to a place.
func (c *conditions) query(order string, limit int) (string, []any) {
	args := append(c.args[:len(c.args):len(c.args)], limit)
	sql := "SELECT " + fields + " FROM events" +
		" JOIN places p ON p.event = id WHERE " +
		strings.Join(c.where, " AND ") + " ORDER BY " + order +
		" LIMIT $" + strconv.Itoa(len(args))
	return sql, args
}

// topOnly holds of a place whose session is not a subagent. Listing those
// sessions instead would pass nearly every session there is to each query.
func topOnly(place string) string {
	return "EXISTS (SELECT 1 FROM sessions s WHERE s.sid = " + place +
		".sid AND s.parent = '')"
}

// holders is what a scope and two times ask of an event and a place where a
// followed session holds it. A zero time does not limit. The caller says
// how to ask that the place is not a subagent's.
func (sc scope) holders(from, to time.Time, top string) *conditions {
	c := &conditions{where: []string{"true"}}
	switch {
	case sc.all:
	case sc.top:
		c.where = append(c.where, top)
	case len(sc.sids) == 1:
		c.add("p.sid = ?", sc.sids[0])
	default:
		c.add("p.sid = ANY(?)", sc.sids)
	}
	sc.narrow(c, from, to)
	return c
}

// narrow adds what is asked of the event itself.
func (sc scope) narrow(c *conditions, from, to time.Time) {
	oneOf(c, "kind", sc.kinds)
	oneOf(c, "role", sc.roles)
	if !from.IsZero() {
		c.add("at >= ?", ceil(from))
	}
	if !to.IsZero() {
		c.add("at < ?", ceil(to))
	}
}

// once keeps, of the places an event has in followed sessions, only the one
// in the first stored, so that the event comes once and that place orders
// it. With one session followed there is nothing to choose.
func (sc scope) once(c *conditions) {
	const first = `NOT EXISTS (SELECT 1 FROM places q
		WHERE q.event = p.event AND q.sid < p.sid AND `
	switch {
	case sc.all:
		c.where = append(c.where, first+"true)")
	case sc.top:
		c.where = append(c.where, first+topOnly("q")+")")
	case len(sc.sids) != 1:
		c.add(first+"q.sid = ANY(?))", sc.sids)
	}
}

// byPosition reports whether a span comes by position rather than by time:
// one session asked for, with no time limits.
func (sc scope) byPosition(span stream.Span) bool {
	asked := len(span.Who) > 0 && len(sc.sids) == 1
	return asked && span.From.IsZero() && span.To.IsZero()
}

// spanned is what a span asks of the events it gives, each once.
func (sc scope) spanned(span stream.Span) *conditions {
	c := sc.holders(span.From, span.To, topOnly("p"))
	sc.once(c)
	return c
}

// spanQuery is the select for a span's events, first to last.
func (sc scope) spanQuery(span stream.Span, limit int) (string, []any) {
	order := earliest
	if sc.byPosition(span) {
		order = "p.position, id"
	}
	return sc.spanned(span).query(order, limit)
}

// latestQuery is the select for a span's timed events, last to first.
func (sc scope) latestQuery(span stream.Span, limit int) (string, []any) {
	order := latest
	if sc.byPosition(span) {
		order = "p.position DESC, id DESC"
	}
	c := sc.spanned(span)
	c.where = append(c.where, "at IS NOT NULL")
	return c.query(order, limit)
}

// ceil is the first time the store can hold that is not before t. Bounding
// with it keeps every stored time returned inside the bounds as given.
func ceil(t time.Time) time.Time {
	cut := t.Truncate(time.Microsecond)
	if cut.Before(t) {
		return cut.Add(time.Microsecond)
	}
	return cut
}

// sessionsQuery is the select for the sessions a span's Who leads to. A who
// with neither a key nor a name leads to none.
func sessionsQuery(span stream.Span) (string, []any) {
	var keys, names [][]byte
	for _, who := range span.Who {
		if who.Session != "" {
			keys = append(keys, []byte(who.Session))
		}
		if who.Name != "" {
			names = append(names, []byte(who.Name))
		}
	}
	if span.Subs {
		return withSubs, []any{keys, names}
	}
	return byKeyOrName, []any{keys, names}
}

// follow works out what a span looks among.
func follow(
	ctx context.Context, tx pgx.Tx, span stream.Span,
) (scope, error) {
	var sc scope
	sc.kinds, sc.roles = numbers(span.Kinds), numbers(span.Roles)
	if len(span.Who) == 0 {
		sc.all, sc.top = span.Subs, !span.Subs
		return sc, nil
	}
	sql, args := sessionsQuery(span)
	defer measure.Stage(ctx, "who")()
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return sc, err
	}
	sc.sids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	return sc, err
}

// Span returns the first limit events of a span. From is in it and To is
// not. An event that several sessions hold comes once.
//
// When Who leads to one session, and neither From nor To is set, all its
// events come by position. Otherwise they come by time, ties by session and
// then position, untimed ones last and only if neither is set.
func (s *Store) Span(
	ctx context.Context, span stream.Span, limit int,
) (got []Stored, err error) {
	ctx, m := measure.Begin(ctx, "store.span")
	defer m.End(&err)
	noteSpan(ctx, span)
	err = s.view(ctx, func(tx pgx.Tx) error {
		sc, err := follow(ctx, tx, span)
		if err != nil {
			return err
		}
		sql, args := sc.spanQuery(span, max(limit, 0))
		got, err = s.find(ctx, tx, sql, args...)
		return err
	})
	return outcome("span", got, err)
}

// Nearest returns the last timed event before the moment and the first at
// or after it, each nil when there is none. It looks among what the span
// follows, and takes no notice of its From and To.
func (s *Store) Nearest(
	ctx context.Context, moment time.Time, span stream.Span,
) (before, after *Stored, err error) {
	ctx, m := measure.Begin(ctx, "store.nearest")
	defer m.End(&err)
	noteSpan(ctx, span)
	edge := ceil(moment)
	err = s.view(ctx, func(tx pgx.Tx) error {
		sc, err := follow(ctx, tx, span)
		if err != nil {
			return err
		}
		before, err = s.one(ctx, tx, sc, "at < ?", edge, latest)
		if err != nil {
			return err
		}
		after, err = s.one(ctx, tx, sc, "at >= ?", edge, earliest)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("store: nearest: %w", err)
	}
	return before, after, nil
}

// one finds the first event in an order on one side of a moment, or nil.
func (s *Store) one(
	ctx context.Context, tx pgx.Tx, sc scope,
	side string, edge time.Time, order string,
) (*Stored, error) {
	c := sc.holders(time.Time{}, time.Time{}, topOnly("p"))
	sc.once(c)
	c.add(side, edge)
	sql, args := c.query(order, 1)
	got, err := s.find(ctx, tx, sql, args...)
	if err != nil || len(got) == 0 {
		return nil, err
	}
	return &got[0], nil
}
