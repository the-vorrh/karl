package store

// A tally could not read its span: there is too much of it. So the store
// keeps counts as events are placed. A row counts the events of one UTC
// day, kind and role that the same set of sessions holds.
//
// That is exact for an event that several hold: a tally looks at which of
// them a span follows, and what those are called, when it is asked.
//
// A set of holders is keyed by a hash of itself, since an event resumed
// into hundreds of sessions has more holders than an index entry takes.
//
// The counts change in the statement that changes the places, so the two
// cannot disagree. Only an event's holders move it between rows, since its
// time, kind and role never change once stored.

import (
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

// countsMigration makes the counts, and counts what is stored already. It
// takes the writers' lock first, so that nothing is placed meanwhile.
//
// An event of no role counts under -1, and one of no time under the day
// before all days, since neither can be null in a key.
const countsMigration = `
SELECT pg_advisory_xact_lock(1801547372, 'events'::regclass::oid::int);
CREATE TABLE counts (
	party uuid NOT NULL,
	holders bigint[] NOT NULL,
	day date NOT NULL,
	kind integer NOT NULL,
	role integer NOT NULL,
	n bigint NOT NULL,
	PRIMARY KEY (party, day, kind, role)
) WITH (fillfactor = 80);
CREATE INDEX counts_day ON counts (day);
CREATE INDEX counts_holders ON counts USING gin (holders);
INSERT INTO counts ` + recounted

// recounted counts every held event, as the counts should stand.
const recounted = `
SELECT md5(holders::text)::uuid, holders, day, kind, role, count(*) FROM (
	SELECT array_agg(p.sid ORDER BY p.sid) AS holders,
		coalesce((e.at AT TIME ZONE 'UTC')::date, '-infinity') AS day,
		e.kind, coalesce(e.role, -1) AS role
	FROM events e JOIN places p ON p.event = e.id
	GROUP BY e.id) AS each
GROUP BY holders, day, kind, role`

// recount ends a statement that has a table named delta, of holders, day,
// kind, role and how many more. One row may gain and lose at once.
const recount = `
INSERT INTO counts
SELECT md5(holders::text)::uuid, holders, day, kind, role, sum(d)
FROM delta GROUP BY holders, day, kind, role
ON CONFLICT (party, day, kind, role)
DO UPDATE SET n = counts.n + excluded.n`

// countedAs is the day and role an event e counts under.
const countedAs = `
	coalesce((e.at AT TIME ZONE 'UTC')::date, '-infinity') AS day,
	e.kind, coalesce(e.role, -1) AS role`

// countedSelect adds up the counts a span asks of, by holders, month and
// role. They are added up here, since there are far more days than months.
const countedSelect = `
SELECT holders, CASE WHEN day = '-infinity' THEN ''
	ELSE to_char(day, 'YYYY-MM') END AS month, role, sum(n)::bigint
FROM counts WHERE `

// holding asks that one of the sessions hold a row's events. An index finds a
// few. For many, comparing two arrays costs their lengths multiplied, where
// nearly every row has one holder and that one can be looked up in a hash.
func holding(sids []int64) string {
	if len(sids) <= fewSessions {
		return "holders && ?"
	}
	return "(holders[1] = ANY(?) OR cardinality(holders) > 1" +
		" AND holders && ?)"
}

// fewSessions is as many as holding leaves to the index.
const fewSessions = 8

// counted asks for the counts of a span's whole days, from lo up to hi. A
// zero time does not limit, and none asks for no days. Untimed events are
// asked for whatever the times.
func (sc scope) counted(lo, hi time.Time, none bool) *conditions {
	c := &conditions{where: []string{"n <> 0"}}
	oneOf(c, "kind", sc.kinds)
	if !sc.all && !sc.top {
		c.add(holding(sc.sids), sc.sids)
	}
	if !lo.IsZero() {
		c.add("(day >= ? OR day = '-infinity')", date(lo))
	}
	if !hi.IsZero() {
		c.add("day < ?", date(hi))
	}
	if none {
		c.where = append(c.where, "day = '-infinity'")
	}
	return c
}

// countedQuery is the select for the counts a split asks of.
func (sc scope) countedQuery(s split) (string, []any) {
	c := sc.counted(s.lo, s.hi, s.none)
	where := strings.Join(c.where, " AND ")
	return countedSelect + where + " GROUP BY 1, 2, 3", c.args
}

// reachSelect goes back from the latest day, adding up, and gives the last
// day with any and the one by which there are enough.
const reachSelect = `
SELECT max(day), max(day) FILTER (WHERE total >= $%d) FROM (
	SELECT day, sum(sum(n)) OVER (ORDER BY day DESC) AS total
	FROM counts WHERE %s GROUP BY day) AS back`

// reachQuery is the select for how far back the last limit of the timed
// events wanted go. Unlike a tally it leaves out the roles not asked for.
func (sc scope) reachQuery(r reckoning, limit int) (string, []any) {
	c := sc.counted(r.split.lo, r.split.hi, r.split.none)
	c.where = append(c.where, "day > '-infinity'")
	oneOf(c, "role", sc.roles)
	if sc.top {
		subs := []int64{}
		for sid, sub := range r.subs {
			if sub {
				subs = append(subs, sid)
			}
		}
		c.add("NOT holders <@ ?", subs)
	}
	where := strings.Join(c.where, " AND ")
	args := append(c.args, limit)
	return fmt.Sprintf(reachSelect, len(args), where), args
}

// date is the day of a time, as the counts hold it.
func date(t time.Time) pgtype.Date {
	return pgtype.Date{Time: t, Valid: true}
}

// subtotal is one row of countedSelect: how many events the same holders
// have of one month and role.
type subtotal struct {
	holders []int64
	month   string
	role    int32
	n       int
}

// split is how a span's times are answered: whole days from the counts, and
// what is left at either end from the events.
type split struct {
	// lo and hi bound the whole days, a zero one being no bound, and none
	// says there are no whole days.
	lo, hi time.Time
	none   bool
	// edges are the spans of time to count from events.
	edges [][2]time.Time
}

// divide splits a span's times at the midnights within them.
func divide(from, to time.Time) split {
	var s split
	const day = 24 * time.Hour
	if !from.IsZero() {
		from = ceil(from).UTC()
		s.lo = from.Truncate(day)
		if s.lo.Before(from) {
			s.lo = s.lo.Add(day)
		}
	}
	if !to.IsZero() {
		to = ceil(to).UTC()
		s.hi = to.Truncate(day)
	}
	if !s.lo.IsZero() && !s.hi.IsZero() && !s.lo.Before(s.hi) {
		s.none, s.edges = true, [][2]time.Time{{from, to}}
		return s
	}
	if !from.IsZero() && from.Before(s.lo) {
		s.edges = append(s.edges, [2]time.Time{from, s.lo})
	}
	if !to.IsZero() && s.hi.Before(to) {
		s.edges = append(s.edges, [2]time.Time{s.hi, to})
	}
	return s
}

// tallying is a tally being added up.
type tallying struct {
	who, months, platforms counter
	undated                int
}

// follows gives those of the holders that a scope follows.
func (sc scope) follows(holders []int64, subs map[int64]bool) []int64 {
	switch {
	case sc.all:
		return holders
	case sc.top:
		return slices.DeleteFunc(slices.Clone(holders),
			func(sid int64) bool { return subs[sid] })
	}
	return slices.DeleteFunc(slices.Clone(holders),
		func(sid int64) bool { return !slices.Contains(sc.sids, sid) })
}

// keptCounts reads the counts a span asks of.
func (sc scope) keptCounts(
	ctx context.Context, tx pgx.Tx, s split,
) ([]subtotal, error) {
	sql, args := sc.countedQuery(s)
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSubtotal)
}

// scanSubtotal reads one row of countedSelect.
func scanSubtotal(r pgx.CollectableRow) (subtotal, error) {
	var c subtotal
	err := r.Scan(&c.holders, &c.month, &c.role, &c.n)
	return c, err
}

// labelled reads what each session holding any of the counts is called, and
// which of them are subagents.
func labelled(
	ctx context.Context, tx pgx.Tx, counts []subtotal,
) (map[int64]label, map[int64]bool, error) {
	var sids []int64
	for _, c := range counts {
		sids = append(sids, c.holders...)
	}
	slices.Sort(sids)
	const read = `SELECT sid, called, platform, parent <> ''
		FROM sessions WHERE sid = ANY($1)`
	rows, err := tx.Query(ctx, read, slices.Compact(sids))
	if err != nil {
		return nil, nil, err
	}
	labels, subs := map[int64]label{}, map[int64]bool{}
	var sid int64
	var name, platform string
	var sub bool
	to := []any{&sid, into(&name), into(&platform), &sub}
	_, err = pgx.ForEachRow(rows, to, func() error {
		labels[sid], subs[sid] = label{name, platform}, sub
		return nil
	})
	return labels, subs, err
}

// add counts one row for a span. timed says the span has a time limit, which
// leaves untimed events out of all but the count of them.
func (t *tallying) add(
	sc scope, c subtotal, labels map[int64]label,
	subs map[int64]bool, timed bool,
) {
	followed := sc.follows(c.holders, subs)
	if len(followed) == 0 {
		return
	}
	if c.month == "" {
		t.undated += c.n
		if timed {
			return
		}
	}
	if !sc.wants(c.role) {
		return
	}
	t.months[c.month] += c.n
	name := func(sid int64) string { return labels[sid].name }
	platform := func(sid int64) string { return labels[sid].platform }
	t.who.times(followed, name, c.n)
	t.platforms.times(followed, platform, c.n)
}

// times counts n events under each different value their holders have.
func (c counter) times(holders []int64, value func(int64) string, n int) {
	for i, sid := range holders {
		v := value(sid)
		same := func(other int64) bool { return value(other) == v }
		if !slices.ContainsFunc(holders[:i], same) {
			c[v] += n
		}
	}
}

// reckoning is what has been read of the counts a span asks of.
type reckoning struct {
	split  split
	counts []subtotal
	labels map[int64]label
	subs   map[int64]bool
}

// reckon reads the counts of a span's whole days, and what they are of.
func (sc scope) reckon(
	ctx context.Context, tx pgx.Tx, span stream.Span,
) (r reckoning, err error) {
	defer measure.Stage(ctx, "tally")()
	r.split = divide(span.From, span.To)
	if r.counts, err = sc.keptCounts(ctx, tx, r.split); err != nil {
		return r, err
	}
	r.labels, r.subs, err = labelled(ctx, tx, r.counts)
	return r, err
}

// reach is the times that hold the last limit of the events wanted. from is
// a midnight with that many at or after it, or zero when the counts do not
// show so many. to is the midnight after the last day with any, or zero.
func (sc scope) reach(
	ctx context.Context, tx pgx.Tx, r reckoning, limit int,
) (from, to time.Time, err error) {
	defer measure.Stage(ctx, "tally")()
	var last, enough pgtype.Date
	sql, args := sc.reachQuery(r, limit)
	err = tx.QueryRow(ctx, sql, args...).Scan(&last, &enough)
	if last.Valid {
		to = last.Time.AddDate(0, 0, 1)
	}
	if enough.Valid {
		from = enough.Time
	}
	return from, to, err
}

// wants says whether a span's roles take in this one.
func (sc scope) wants(role int32) bool {
	return len(sc.roles) == 0 || slices.Contains(sc.roles, role)
}

// tally counts everything in a span: its whole days from what was reckoned,
// and the rest from the events.
func (sc scope) tally(
	ctx context.Context, tx pgx.Tx, span stream.Span, r reckoning,
) (Tally, error) {
	defer measure.Stage(ctx, "tally")()
	t := &tallying{who: counter{}, months: counter{}, platforms: counter{}}
	timed := !span.From.IsZero() || !span.To.IsZero()
	for _, c := range r.counts {
		t.add(sc, c, r.labels, r.subs, timed)
	}
	for _, edge := range r.split.edges {
		span.From, span.To = edge[0], edge[1]
		if err := sc.readTally(ctx, tx, span, t); err != nil {
			return Tally{}, err
		}
	}
	return Tally{Who: t.who.sorted(), Months: t.months.sorted(),
		Platforms: t.platforms.sorted(), Undated: t.undated}, nil
}

// bucket is a day, kind and role that events are counted under.
type bucket struct {
	day        pgtype.Date
	kind, role int32
}

// bucketOf is where an event counts, which must agree with countedAs.
func bucketOf(p *prepared) bucket {
	b := bucket{kind: p.kind, role: -1,
		day: pgtype.Date{InfinityModifier: pgtype.NegativeInfinity,
			Valid: true}}
	if p.at.Valid {
		year, month, day := p.at.Time.UTC().Date()
		b.day = date(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
	}
	if p.role.Valid {
		b.role = p.role.Int32
	}
	return b
}

// newCounts counts events that only one session holds.
const newCounts = `
WITH delta AS (
	SELECT ARRAY[$1::bigint] AS holders, day, kind, role, d
	FROM unnest($2::date[], $3::integer[], $4::integer[], $5::bigint[])
		AS batch (day, kind, role, d))` + recount

// countNew counts a write's new events, adding them up first, since a great
// many of them fall under a few days, kinds and roles.
func countNew(
	ctx context.Context, tx pgx.Tx, sid int64, fresh []*prepared,
) error {
	sums := map[bucket]int64{}
	for _, p := range fresh {
		sums[bucketOf(p)]++
	}
	if len(sums) == 0 {
		return nil
	}
	var days []pgtype.Date
	var kinds, roles []int32
	var ns []int64
	for b, n := range sums {
		days, kinds = append(days, b.day), append(kinds, b.kind)
		roles, ns = append(roles, b.role), append(ns, n)
	}
	_, err := tx.Exec(ctx, newCounts, sid, days, kinds, roles, ns)
	return err
}
