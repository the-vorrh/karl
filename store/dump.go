package store

// Everything stored, given a row at a time from one picture of the database,
// for a backup to keep and Load to put back. A row is what a table holds,
// with no event decoded, so that what comes back is what was there.
//
// The events come in the order they are laid, block by block, so each block
// is unpacked once and only one is held. Numbers of sessions and events are
// kept, since which name holds, and the order of holders, go by them.

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store/internal/block"
)

// Row is one thing stored: a *SessionRow, *EventRow, *NameRow or *MarkRow.
type Row interface{ row() }

// SessionRow is a session.
type SessionRow struct {
	ID                                  int64
	Key, Platform, Native, Parent       []byte
	About, AboutTitle, Called, TitleNow []byte
	// First and Last are the times it covers, or nil.
	First, Last *time.Time
}

// EventRow is an event, its bytes as stored, and who holds it where.
type EventRow struct {
	ID  int64
	Ref []byte
	// At is when it happened, or nil.
	At     *time.Time
	Kind   int32
	Role   *int32
	Medium []byte
	// Data is the event as it is laid, a vulture Event without its
	// holder's cite, or nil when Lost.
	Data []byte
	// Lost says its block could not be read, so there is no Data.
	Lost   bool
	Places []PlaceRow
	// Starts says this event begins a block, of a session's results or
	// of its other events. Those that follow are in it, up to the next.
	Starts *BlockRow
}

// BlockRow is the block an event begins.
type BlockRow struct {
	Session int64
	Results bool
}

// PlaceRow is one session's hold on an event.
type PlaceRow struct{ Session, Position, Line int64 }

// NameRow is a name a session was given.
type NameRow struct {
	Session, Event, Position int64
	Kind                     int32
	Text                     []byte
}

// MarkRow is where a source was last read to.
type MarkRow struct{ Source, Mark []byte }

// row marks a session as a Row.
func (*SessionRow) row() {}

// row marks an event as a Row.
func (*EventRow) row() {}

// row marks a name as a Row.
func (*NameRow) row() {}

// row marks a mark as a Row.
func (*MarkRow) row() {}

// dumped is how many events are read from the database at a time.
const dumped = 2000

// Dump shows visit every row, as one picture of the database holds them:
// sessions, then events, names and marks. Writers go on meanwhile and are
// not seen. An error from visit ends it.
func (s *Store) Dump(
	ctx context.Context, visit func(Row) error,
) (err error) {
	ctx, m := measure.Begin(ctx, "store.dump")
	defer m.End(&err)
	err = s.view(ctx, func(tx pgx.Tx) error {
		// It holds no lock, and is idle while visit writes, which may
		// be to somewhere slow.
		const wait = `SET LOCAL idle_in_transaction_session_timeout = 0`
		if _, err := tx.Exec(ctx, wait); err != nil {
			return err
		}
		if err := dumpSessions(ctx, tx, visit); err != nil {
			return err
		}
		if err := dumpEvents(ctx, tx, visit); err != nil {
			return err
		}
		if err := dumpNames(ctx, tx, visit); err != nil {
			return err
		}
		return dumpMarks(ctx, tx, visit)
	})
	if err != nil {
		return fmt.Errorf("store: dump: %w", err)
	}
	return nil
}

// streamed shows visit each row of a query as it comes.
func streamed(
	ctx context.Context, tx pgx.Tx, sql string, to []any,
	visit func() error,
) error {
	// A query that fails says so when its rows are read.
	rows, _ := tx.Query(ctx, sql)
	_, err := pgx.ForEachRow(rows, to, visit)
	return err
}

// dumpSessions gives the sessions, lowest number first.
func dumpSessions(
	ctx context.Context, tx pgx.Tx, visit func(Row) error,
) error {
	const read = `SELECT sid, key, platform, native, parent, about,
		about_title, called, title, first_at, last_at
		FROM sessions ORDER BY sid`
	var r SessionRow
	to := []any{&r.ID, &r.Key, &r.Platform, &r.Native, &r.Parent,
		&r.About, &r.AboutTitle, &r.Called, &r.TitleNow, &r.First,
		&r.Last}
	return streamed(ctx, tx, read, to, func() error {
		one := r
		r = SessionRow{}
		return visit(&one)
	})
}

// dumpNames gives the names.
func dumpNames(
	ctx context.Context, tx pgx.Tx, visit func(Row) error,
) error {
	const read = `SELECT sid, event, position, kind, text FROM names
		ORDER BY sid, event`
	var r NameRow
	to := []any{&r.Session, &r.Event, &r.Position, &r.Kind, &r.Text}
	return streamed(ctx, tx, read, to, func() error {
		one := r
		r.Text = nil
		return visit(&one)
	})
}

// dumpMarks gives the marks.
func dumpMarks(
	ctx context.Context, tx pgx.Tx, visit func(Row) error,
) error {
	const read = `SELECT source, mark FROM marks ORDER BY source`
	var r MarkRow
	return streamed(ctx, tx, read, []any{&r.Source, &r.Mark}, func() error {
		one := r
		r = MarkRow{}
		return visit(&one)
	})
}

// laid is an event's row and where its bytes are.
type laid struct {
	row  *EventRow
	slot slot
}

// dumpEvents gives the events, a block's together.
func dumpEvents(
	ctx context.Context, tx pgx.Tx, visit func(Row) error,
) error {
	const open = `DECLARE dump NO SCROLL CURSOR FOR
		SELECT id, ref, at, kind, role, medium, block, start, length
		FROM events ORDER BY block, start, id`
	if _, err := tx.Exec(ctx, open); err != nil {
		return err
	}
	var held reading
	for {
		some, err := fetched(ctx, tx)
		if err != nil || len(some) == 0 {
			return err
		}
		if err := placesOf(ctx, tx, some); err != nil {
			return err
		}
		for i, one := range some {
			// Each row is let go of once shown, since a fetch's
			// worth of large events is much.
			some[i] = laid{}
			if err := held.fill(ctx, tx, one); err != nil {
				return err
			}
			if err := visit(one.row); err != nil {
				return err
			}
		}
	}
}

// fetched reads the next events from the cursor.
func fetched(ctx context.Context, tx pgx.Tx) ([]laid, error) {
	rows, _ := tx.Query(ctx, fmt.Sprintf("FETCH %d FROM dump", dumped))
	scan := func(row pgx.CollectableRow) (laid, error) {
		one := laid{row: &EventRow{}}
		r := one.row
		err := row.Scan(&r.ID, &r.Ref, &r.At, &r.Kind, &r.Role,
			&r.Medium, &one.slot.block, &one.slot.start,
			&one.slot.length)
		return one, err
	}
	return pgx.CollectRows(rows, scan)
}

// placesOf gives each event its places.
func placesOf(ctx context.Context, tx pgx.Tx, some []laid) error {
	const read = `SELECT event, sid, position, line FROM places
		WHERE event = ANY($1) ORDER BY event, sid`
	by := make(map[int64]*EventRow, len(some))
	for _, one := range some {
		by[one.row.ID] = one.row
	}
	ids := column(some, func(one laid) int64 { return one.row.ID })
	rows, _ := tx.Query(ctx, read, ids)
	var event int64
	var p PlaceRow
	to := []any{&event, &p.Session, &p.Position, &p.Line}
	_, err := pgx.ForEachRow(rows, to, func() error {
		by[event].Places = append(by[event].Places, p)
		return nil
	})
	return err
}

// reading is the one block held unpacked as the events are given.
type reading struct {
	id    int64
	block *block.Block
}

// fill gives an event its bytes, unpacking its block when it is a new one.
func (h *reading) fill(ctx context.Context, tx pgx.Tx, one laid) error {
	if one.slot.block != h.id || h.id == 0 {
		starts, b, err := opened(ctx, tx, one.slot.block)
		if err != nil {
			return err
		}
		h.id, h.block, one.row.Starts = one.slot.block, b, starts
	}
	if h.block == nil {
		one.row.Lost = true
		return nil
	}
	data, err := h.block.At(one.slot.start, one.slot.length)
	one.row.Data, one.row.Lost = data, err != nil
	return nil
}

// opened reads and unpacks a block. One that is missing or will not unpack
// is nil, and its events are lost.
func opened(
	ctx context.Context, tx pgx.Tx, id int64,
) (*BlockRow, *block.Block, error) {
	const read = `SELECT sid, results, size, data FROM blocks WHERE id = $1`
	var of BlockRow
	var size int
	var data []byte
	rows, _ := tx.Query(ctx, read, id)
	found := false
	_, err := pgx.ForEachRow(rows,
		[]any{&of.Session, &of.Results, &size, &data},
		func() error { found = true; return nil })
	if err != nil || !found {
		return nil, nil, err
	}
	b, err := block.Open(data, size)
	if err != nil {
		return nil, nil, nil
	}
	return &of, b, nil
}
