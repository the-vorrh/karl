package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// migrations bring the tables up to date, each applied once. A change is a
// new entry at the end, and an entry that has shipped is never edited.
//
// Strings are bytea because Postgres text refuses zero bytes. What a span
// does not ask about is inside the event, in a block.
//
// Blocks are compressed already, so Postgres is told not to try again.
//
// Places name events and sessions with no foreign keys. Checking them row
// by row was a third of the time a Put took, and only the store, holding
// the writers' lock, adds or removes either.
var migrations = []string{`
CREATE TABLE sessions (
	sid bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	key bytea NOT NULL UNIQUE,
	platform bytea NOT NULL,
	native bytea NOT NULL,
	parent bytea NOT NULL,
	about bytea NOT NULL,
	about_title bytea NOT NULL,
	called bytea NOT NULL DEFAULT '',
	title bytea NOT NULL DEFAULT '',
	first_at timestamptz,
	last_at timestamptz
);
CREATE INDEX sessions_called ON sessions USING hash (called);
CREATE INDEX sessions_native ON sessions (native);
CREATE INDEX sessions_parent ON sessions (platform, parent)
	WHERE parent <> '';
CREATE TABLE blocks (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	sid bigint NOT NULL REFERENCES sessions,
	size integer NOT NULL,
	live integer NOT NULL,
	results boolean NOT NULL,
	data bytea NOT NULL
);
ALTER TABLE blocks ALTER COLUMN data SET STORAGE EXTERNAL;
CREATE INDEX blocks_last ON blocks (sid, results, id);
CREATE TABLE events (
	id bigint GENERATED ALWAYS AS IDENTITY,
	at timestamptz,
	block bigint NOT NULL,
	start integer NOT NULL,
	length integer NOT NULL,
	kind integer NOT NULL,
	role integer,
	ref bytea NOT NULL UNIQUE,
	medium bytea NOT NULL,
	PRIMARY KEY (id) INCLUDE (at, kind, role)
);
CREATE INDEX events_at ON events (at, id);
CREATE INDEX events_kind ON events (kind, at, id);
CREATE INDEX events_role ON events (role, at, id) WHERE role IS NOT NULL;
CREATE TABLE places (
	event bigint NOT NULL,
	sid bigint NOT NULL,
	position bigint NOT NULL,
	line bigint NOT NULL,
	PRIMARY KEY (event, sid)
);
CREATE INDEX places_session ON places (sid, position, event);
CREATE TABLE names (
	sid bigint NOT NULL REFERENCES sessions,
	event bigint NOT NULL,
	position bigint NOT NULL,
	kind integer NOT NULL,
	text bytea NOT NULL,
	PRIMARY KEY (sid, event)
);
CREATE TABLE marks (source bytea PRIMARY KEY, mark bytea NOT NULL);
CREATE TABLE generation (n bigint NOT NULL);
INSERT INTO generation
	SELECT 1 + floor(random() * 4611686018427387904)::bigint;
`, countsMigration, reachMigration}

// migrate applies what is missing in one transaction, under a lock, so
// that processes opening at once take turns.
func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	apply := func(tx pgx.Tx) error {
		const lock = `SELECT pg_advisory_xact_lock($1, 0)`
		if _, err := tx.Exec(ctx, lock, lockSpace); err != nil {
			return err
		}
		have, err := version(ctx, tx)
		if err != nil {
			return err
		}
		return upgrade(ctx, tx, have)
	}
	return pgx.BeginTxFunc(ctx, pool, readCommitted, apply)
}

// version reads how many migrations the database has had.
func version(ctx context.Context, tx pgx.Tx) (int, error) {
	const table = `CREATE TABLE IF NOT EXISTS schema_version
		(version int PRIMARY KEY)`
	if _, err := tx.Exec(ctx, table); err != nil {
		return 0, err
	}
	const latest = `SELECT coalesce(max(version), 0) FROM schema_version`
	var have int
	err := tx.QueryRow(ctx, latest).Scan(&have)
	return have, err
}

// upgrade runs the migrations after have, recording each. A database newer
// than this build is refused, since its tables may mean something else.
func upgrade(ctx context.Context, tx pgx.Tx, have int) error {
	if have > len(migrations) {
		const newer = "version %d is newer than %d"
		return fmt.Errorf(newer, have, len(migrations))
	}
	const record = `INSERT INTO schema_version VALUES ($1)`
	for next := have; next < len(migrations); next++ {
		if _, err := tx.Exec(ctx, migrations[next]); err != nil {
			return fmt.Errorf("version %d: %w", next+1, err)
		}
		if _, err := tx.Exec(ctx, record, next+1); err != nil {
			return err
		}
	}
	return nil
}
