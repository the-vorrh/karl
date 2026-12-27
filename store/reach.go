package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// reachMigration makes room for how far each copy of a source has been
// read, and for where its lines are.
const reachMigration = `
CREATE TABLE reaches (
	id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	copy bytea NOT NULL UNIQUE,
	state bytea NOT NULL DEFAULT '',
	-- when the file read was last written, and never for one read part way
	modified timestamptz NOT NULL DEFAULT '-infinity'
);
CREATE TABLE reach_lines (
	reach integer NOT NULL,
	ref bigint NOT NULL,
	line bigint NOT NULL,
	off bigint NOT NULL,
	length bigint NOT NULL,
	PRIMARY KEY (reach, ref, line)
);
`

// enterReach makes sure a copy has its row.
const enterReach = `INSERT INTO reaches (copy) VALUES ($1)
	ON CONFLICT (copy) DO NOTHING`

// addLines puts lines in a copy's index.
const addLines = `INSERT INTO reach_lines
SELECT r.id, l.ref, l.line, l.off, l.length
FROM reaches r, unnest($2::bigint[], $3::bigint[], $4::bigint[],
	$5::bigint[]) AS l (ref, line, off, length)
WHERE r.copy = $1
ON CONFLICT DO NOTHING`

// Reached returns the state a copy was last read to, or nil if there is
// none.
func (s *Store) Reached(
	ctx context.Context, copy string,
) (state []byte, err error) {
	ctx, m := measure.Begin(ctx, "store.reached")
	defer m.End(&err)
	const read = `SELECT state FROM reaches WHERE copy = $1`
	err = s.pool.QueryRow(ctx, read, []byte(copy)).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) || len(state) == 0 && err == nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: reached: %w", err)
	}
	return state, nil
}

// Forget drops a copy's state and index together, so that neither is ever
// trusted without the other.
func (s *Store) Forget(ctx context.Context, copy string) (err error) {
	ctx, m := measure.Begin(ctx, "store.forget")
	defer m.End(&err)
	const lines = `DELETE FROM reach_lines USING reaches
		WHERE reach = id AND copy = $1`
	const state = `DELETE FROM reaches WHERE copy = $1`
	drop := func(tx pgx.Tx) error {
		for _, statement := range []string{lines, state} {
			_, err := tx.Exec(ctx, statement, []byte(copy))
			if err != nil {
				return err
			}
		}
		return nil
	}
	err = pgx.BeginTxFunc(ctx, s.pool, readCommitted, drop)
	if err != nil {
		return fmt.Errorf("store: forget: %w", err)
	}
	return nil
}

// FindLines returns the lines of a copy held under any of the refs.
func (s *Store) FindLines(
	ctx context.Context, copy string, refs []int64,
) (found []stream.Line, err error) {
	ctx, m := measure.Begin(ctx, "store.findlines")
	defer m.End(&err)
	const read = `SELECT ref, line, off, length
		FROM reach_lines, reaches
		WHERE reach = id AND copy = $1 AND ref = ANY($2)`
	rows, err := s.pool.Query(ctx, read, []byte(copy), refs)
	if err == nil {
		scan := pgx.RowToStructByPos[stream.Line]
		found, err = pgx.CollectRows(rows, scan)
	}
	if err != nil {
		return nil, fmt.Errorf("store: find lines: %w", err)
	}
	measure.Add(ctx, "lines", int64(len(found)))
	return found, nil
}

// AddLines adds lines to a copy's index. Until a state is saved that covers
// them, nothing reads them.
func (s *Store) AddLines(
	ctx context.Context, copy string, lines []stream.Line,
) (err error) {
	ctx, m := measure.Begin(ctx, "store.addlines")
	defer m.End(&err)
	add := func(tx pgx.Tx) error { return index(ctx, tx, copy, lines) }
	err = pgx.BeginTxFunc(ctx, s.pool, readCommitted, add)
	if err != nil {
		return fmt.Errorf("store: add lines: %w", err)
	}
	return nil
}

// index puts lines in a copy's index, making its row if need be.
func index(
	ctx context.Context, tx pgx.Tx, copy string, lines []stream.Line,
) error {
	if _, err := tx.Exec(ctx, enterReach, []byte(copy)); err != nil {
		return err
	}
	refs, numbers := make([]int64, len(lines)), make([]int64, len(lines))
	offsets, sizes := make([]int64, len(lines)), make([]int64, len(lines))
	for i, line := range lines {
		refs[i], numbers[i] = line.Ref, line.Number
		offsets[i], sizes[i] = line.Offset, line.Length
	}
	measure.Add(ctx, "lines", int64(len(lines)))
	_, err := tx.Exec(ctx, addLines, []byte(copy), refs, numbers,
		offsets, sizes)
	return err
}

// Lapse drops the state and index of every copy whose file was last written
// before a time, so that only those that may still grow keep any.
func (s *Store) Lapse(ctx context.Context, before time.Time) (err error) {
	ctx, m := measure.Begin(ctx, "store.lapse")
	defer m.End(&err)
	const drop = `WITH gone AS
		(DELETE FROM reaches WHERE modified < $1 RETURNING id)
		DELETE FROM reach_lines USING gone WHERE reach = gone.id`
	tag, err := s.pool.Exec(ctx, drop, before)
	if err != nil {
		return fmt.Errorf("store: lapse: %w", err)
	}
	measure.Add(ctx, "lines", tag.RowsAffected())
	return nil
}

// PutReached is Put of a read's last items, and in the same transaction
// saves what that read got to, so that a crash can skip none.
func (s *Store) PutReached(
	ctx context.Context, session stream.Session, items []stream.Item,
	reach stream.Reach,
) (added int, err error) {
	ctx, m := measure.Begin(ctx, "store.put")
	defer m.End(&err)
	events, err := readied(ctx, session, items, 0, nil)
	if err == nil {
		err = s.write(ctx, func(tx pgx.Tx) error {
			sid, err := enter(ctx, tx, session)
			if err == nil {
				added, err = s.hold(ctx, tx, sid, events)
			}
			if err == nil && reach.Close != nil {
				now := closingPut{sid, added, reach.Close}
				err = now.write(ctx, tx, events)
			}
			if err == nil {
				err = save(ctx, tx, reach)
			}
			return err
		})
	}
	if err != nil {
		return 0, fmt.Errorf("store: put %q: %w", session.Key, err)
	}
	s.grown(ctx, added)
	return added, nil
}

// save writes a copy's state and its last lines.
func save(ctx context.Context, tx pgx.Tx, reach stream.Reach) error {
	if reach.Copy == "" {
		return nil
	}
	if err := index(ctx, tx, reach.Copy, reach.Lines); err != nil {
		return err
	}
	const write = `UPDATE reaches SET state = $2, modified = $3
		WHERE copy = $1`
	state := reach.State
	if state == nil {
		state = []byte{}
	}
	_, err := tx.Exec(ctx, write, []byte(reach.Copy), state,
		reach.Modified)
	return err
}

// closingPut is what a put of a source's last items has to count.
type closingPut struct {
	sid   int64
	added int
	// close gives the marks to write, told the counts.
	close func(added, held int64) map[string]string
}

// write counts what the session holds of the items, and writes the marks
// that go with that count.
func (of closingPut) write(ctx context.Context, tx pgx.Tx,
	events []prepared) error {
	refs := make([][]byte, len(events))
	for i, event := range events {
		refs[i] = event.ref
	}
	var held int64
	err := tx.QueryRow(ctx, heldBySid, of.sid, refs).Scan(&held)
	if err != nil {
		return err
	}
	const mark = `INSERT INTO marks VALUES ($1, $2)
		ON CONFLICT (source) DO UPDATE SET mark = excluded.mark`
	for source, to := range of.close(int64(of.added), held) {
		_, err := tx.Exec(ctx, mark, []byte(source), []byte(to))
		if err != nil {
			return err
		}
	}
	return nil
}
