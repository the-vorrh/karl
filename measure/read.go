package measure

// What karl slow and karl stats ask.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Stat is how one operation, or one stage of one, went over a period.
type Stat struct {
	// Name is the operation, or operation/stage, and Tags how it was
	// divided, as platform=claude.
	Name, Tags string
	// Calls is how often it ran.
	Calls int64
	// Median is the time half of them came within, and Slow the time all
	// but one in a hundred did. Each is the upper edge of its bucket.
	Median, Slow time.Duration
	// Counts are what it failed, went through and gave back.
	Counts map[string]int64
}

// times reads the times and counts of a period, fastest buckets first.
const times = `SELECT name, tags, le, sum(n)::bigint FROM measure.points
	WHERE at >= $1 AND at < $2 GROUP BY name, tags, le
	ORDER BY name, tags, le`

// Stats says how each operation and stage went from one time to another, in
// the order of their names. Compare two periods by asking twice. One that
// was only counted, as what was dropped is, has no calls.
func (db *DB) Stats(
	ctx context.Context, from, to time.Time,
) ([]Stat, error) {
	rows, err := db.query(ctx, times, from, to)
	if err != nil {
		return nil, fmt.Errorf("measure: stats: %w", err)
	}
	var s stats
	var name, tags string
	var le, n int64
	into := []any{&name, &tags, &le, &n}
	_, err = pgx.ForEachRow(rows, into, func() error {
		s.row(name, tags, le, n)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("measure: stats: %w", err)
	}
	return s.done(), nil
}

// query reads from the schema, which it makes first if need be.
func (db *DB) query(
	ctx context.Context, sql string, args ...any,
) (pgx.Rows, error) {
	if err := db.prepare(ctx); err != nil {
		return nil, err
	}
	return db.pool.Query(ctx, sql, args...)
}

// stats builds Stat from rows.
type stats struct {
	// all are those made so far, and at finds one by name and tags.
	all []Stat
	at  map[[2]string]int
	// counted are the counts, which may come before their operation.
	counted map[[2]string]map[string]int64
	// buckets are the times of each, fastest first.
	buckets map[int][][2]int64
}

// row takes one row. A name with a colon is a count of the operation before
// it, and any other is a time.
func (s *stats) row(name, tags string, le, n int64) {
	if s.at == nil {
		s.at, s.buckets = map[[2]string]int{}, map[int][][2]int64{}
		s.counted = map[[2]string]map[string]int64{}
	}
	if op, count, ok := strings.Cut(name, ":"); ok {
		key := [2]string{op, tags}
		if s.counted[key] == nil {
			s.counted[key] = map[string]int64{}
		}
		s.counted[key][count] += n
		return
	}
	// A time is never under nought. This is a count that is not karl's,
	// as puzzlemouth's of the requests to its controls.
	if le == 0 {
		return
	}
	key := [2]string{name, tags}
	i, ok := s.at[key]
	if !ok {
		i, s.at[key] = len(s.all), len(s.all)
		s.all = append(s.all, Stat{Name: name, Tags: tags})
	}
	s.all[i].Calls += n
	s.buckets[i] = append(s.buckets[i], [2]int64{le, n})
}

// done fills in the middles, the slow ends and the counts.
func (s *stats) done() []Stat {
	for key := range s.counted {
		if _, timed := s.at[key]; !timed {
			s.all = append(s.all, Stat{Name: key[0], Tags: key[1]})
		}
	}
	for i := range s.all {
		a := &s.all[i]
		a.Median = within(s.buckets[i], (a.Calls+1)/2)
		a.Slow = within(s.buckets[i], a.Calls-a.Calls/100)
		a.Counts = s.counted[[2]string{a.Name, a.Tags}]
	}
	slices.SortFunc(s.all, func(a, b Stat) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Tags, b.Tags))
	})
	return s.all
}

// within is the upper edge of the bucket the nth fastest fell in.
func within(buckets [][2]int64, nth int64) time.Duration {
	var seen int64
	for _, b := range buckets {
		if seen += b[1]; seen >= nth {
			return time.Duration(b[0]) * time.Microsecond
		}
	}
	return 0
}

// Slow returns up to limit of the slow stories since a time, slowest first.
func (db *DB) Slow(
	ctx context.Context, since time.Time, limit int,
) ([]Story, error) {
	const read = `SELECT story FROM measure.slow WHERE at >= $1
		ORDER BY took DESC, at LIMIT $2`
	rows, err := db.query(ctx, read, since, max(limit, 0))
	if err != nil {
		return nil, fmt.Errorf("measure: slow: %w", err)
	}
	got, err := pgx.CollectRows(rows, story)
	if err != nil {
		return nil, fmt.Errorf("measure: slow: %w", err)
	}
	return got, nil
}

// story reads one stored story.
func story(row pgx.CollectableRow) (Story, error) {
	var data []byte
	var s Story
	if err := row.Scan(&data); err != nil {
		return s, err
	}
	err := json.Unmarshal(data, &s)
	return s, err
}

// SizesAt returns each size as it was last taken at or before a time.
func (db *DB) SizesAt(
	ctx context.Context, at time.Time,
) (map[string]int64, error) {
	const read = `SELECT DISTINCT ON (what) what, n FROM measure.sizes
		WHERE at <= $1 ORDER BY what, at DESC`
	rows, err := db.query(ctx, read, at)
	if err != nil {
		return nil, fmt.Errorf("measure: sizes: %w", err)
	}
	all := map[string]int64{}
	var what string
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&what, &n}, func() error {
		all[what] = n
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("measure: sizes: %w", err)
	}
	return all, nil
}
