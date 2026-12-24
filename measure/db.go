package measure

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// lockSpace keeps measure's advisory lock apart from any other.
const lockSpace int32 = 0x6b6d6573

// noteBytes is the most of a note that is kept.
const noteBytes = 1000

// migrations make and change the tables, each applied once. A change is a
// new entry at the end.
var migrations = []string{`
CREATE TABLE measure.points (
	at timestamptz NOT NULL, name text NOT NULL, tags text NOT NULL,
	le bigint NOT NULL, n bigint NOT NULL,
	hourly boolean NOT NULL DEFAULT false);
CREATE INDEX points_at ON measure.points (at);
CREATE TABLE measure.slow (
	at timestamptz NOT NULL, name text NOT NULL, took bigint NOT NULL,
	story jsonb NOT NULL);
CREATE INDEX slow_at ON measure.slow (at);
CREATE TABLE measure.sizes (
	at timestamptz NOT NULL, what text NOT NULL, n bigint NOT NULL);
CREATE INDEX sizes_what ON measure.sizes (what, at);
`}

// DB is where measurements are kept: the schema measure, in karl's database.
type DB struct {
	// pool holds the connections.
	pool *pgxpool.Pool
	// mu guards ready, which says the schema has been made.
	mu    sync.Mutex
	ready bool
}

// Open connects to karl's database at url and makes the schema if need be.
func Open(ctx context.Context, url string) (*DB, error) {
	db, err := Later(url)
	if err != nil {
		return nil, err
	}
	if err := db.prepare(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("measure: open: %w", err)
	}
	return db, nil
}

// Later is Open without waiting for the database: it connects, and makes
// the schema, when first used, and tries again each time until it has.
func Later(url string) (*DB, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("measure: open: %w", err)
	}
	config.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return nil, fmt.Errorf("measure: open: %w", err)
	}
	return &DB{pool: pool}, nil
}

// prepare makes the schema, the first time it can.
func (db *DB) prepare(ctx context.Context) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.ready {
		return nil
	}
	err := pgx.BeginFunc(ctx, db.pool, func(tx pgx.Tx) error {
		return migrate(ctx, tx)
	})
	db.ready = err == nil
	return err
}

// migrate applies what is missing, under a lock.
func migrate(ctx context.Context, tx pgx.Tx) error {
	const ready = `SELECT pg_advisory_xact_lock(%d, 0);
		CREATE SCHEMA IF NOT EXISTS measure;
		CREATE TABLE IF NOT EXISTS measure.version
			(version int PRIMARY KEY)`
	if _, err := tx.Exec(ctx, fmt.Sprintf(ready, lockSpace)); err != nil {
		return err
	}
	var have int
	const latest = `SELECT coalesce(max(version), 0) FROM measure.version`
	if err := tx.QueryRow(ctx, latest).Scan(&have); err != nil {
		return err
	}
	if have > len(migrations) {
		const newer = "version %d is newer than %d"
		return fmt.Errorf(newer, have, len(migrations))
	}
	return upgrade(ctx, tx, have)
}

// upgrade runs the migrations after have, recording each.
func upgrade(ctx context.Context, tx pgx.Tx, have int) error {
	for next := have; next < len(migrations); next++ {
		record := fmt.Sprintf(
			"INSERT INTO measure.version VALUES (%d)", next+1)
		_, err := tx.Exec(ctx, migrations[next]+";"+record)
		if err != nil {
			return fmt.Errorf("version %d: %w", next+1, err)
		}
	}
	return nil
}

// Close lets the connections go.
func (db *DB) Close() {
	db.pool.Close()
}

// write stores what was held, all or nothing.
func (db *DB) write(ctx context.Context, h held) error {
	rows := make([][]any, 0, len(h.points))
	for p, n := range h.points {
		rows = append(rows, []any{p.at, p.name, p.tags, p.le, n})
	}
	if err := db.prepare(ctx); err != nil {
		return fmt.Errorf("measure: write: %w", err)
	}
	err := pgx.BeginFunc(ctx, db.pool, func(tx pgx.Tx) error {
		into := pgx.Identifier{"measure", "points"}
		from := pgx.CopyFromRows(rows)
		columns := []string{"at", "name", "tags", "le", "n"}
		_, err := tx.CopyFrom(ctx, into, columns, from)
		if err != nil {
			return err
		}
		return keepSlow(ctx, tx, h.slow)
	})
	if err != nil {
		return fmt.Errorf("measure: write: %w", err)
	}
	return nil
}

// keepSlow stores the slow stories.
func keepSlow(ctx context.Context, tx pgx.Tx, slow []Story) error {
	rows := make([][]any, len(slow))
	for i, s := range slow {
		data, err := json.Marshal(clean(s))
		if err != nil {
			return err
		}
		rows[i] = []any{s.At, s.Name, int64(s.Took), data}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"measure", "slow"},
		[]string{"at", "name", "took", "story"}, pgx.CopyFromRows(rows))
	return err
}

// clean makes a story's notes into text that jsonb will hold, and cuts the
// long ones.
func clean(s Story) Story {
	notes := make(map[string]string, len(s.Notes))
	for name, value := range s.Notes {
		if len(value) > noteBytes {
			value = value[:noteBytes]
		}
		value = strings.ToValidUTF8(value, "\ufffd")
		notes[name] = strings.ReplaceAll(value, "\x00", "\ufffd")
	}
	s.Notes = notes
	return s
}

// sizes stores one taking of sizes.
func (db *DB) sizes(
	ctx context.Context, at time.Time, all map[string]int64,
) error {
	if err := db.prepare(ctx); err != nil {
		return fmt.Errorf("measure: sizes: %w", err)
	}
	rows := make([][]any, 0, len(all))
	for what, n := range all {
		rows = append(rows, []any{at, what, n})
	}
	_, err := db.pool.CopyFrom(ctx, pgx.Identifier{"measure", "sizes"},
		[]string{"at", "what", "n"}, pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("measure: sizes: %w", err)
	}
	return nil
}

// roll turns the rows by the minute from before a time into rows by the
// hour.
func (db *DB) roll(ctx context.Context, before time.Time) error {
	const rollUp = `
		WITH old AS (DELETE FROM measure.points
			WHERE NOT hourly AND at < $1
			RETURNING at, name, tags, le, n)
		INSERT INTO measure.points (at, name, tags, le, n, hourly)
		SELECT date_trunc('hour', at, 'UTC'),
			name, tags, le, sum(n), true
		FROM old GROUP BY 1, 2, 3, 4`
	if err := db.prepare(ctx); err != nil {
		return fmt.Errorf("measure: roll up: %w", err)
	}
	if _, err := db.pool.Exec(ctx, rollUp, before); err != nil {
		return fmt.Errorf("measure: roll up: %w", err)
	}
	return nil
}
