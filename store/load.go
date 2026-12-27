package store

// Putting back what Dump gave, into a database with nothing in it, all or
// nothing. Rows are copied in bulk, which is far quicker than storing each
// session again, and the counts are made from them after.

import (
	"context"
	"errors"
	"fmt"
	"iter"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store/internal/block"
)

// ErrNotEmpty says that Load was asked to fill a database that holds
// something already.
var ErrNotEmpty = errors.New("store: the database is not empty")

// Loaded is how many of each were put.
type Loaded struct{ Sessions, Events, Places, Names, Marks, Lost int }

// loadBytes and loadRows bound what is held before it is copied in.
const (
	loadBytes = 4 << 20
	loadRows  = 10_000
)

// Load puts rows into an empty database, in the order Dump gave them. An
// error from the rows leaves the database as empty as it was, and so does
// any other.
func (s *Store) Load(
	ctx context.Context, rows iter.Seq2[Row, error],
) (n Loaded, err error) {
	ctx, m := measure.Begin(ctx, "store.load")
	defer m.End(&err)
	err = s.write(ctx, func(tx pgx.Tx) error {
		if err := empty(ctx, tx); err != nil {
			return err
		}
		l := &loading{tx: tx, copies: copies()}
		for row, err := range rows {
			if err == nil {
				err = l.take(ctx, row)
			}
			if err != nil {
				return err
			}
		}
		n = l.n
		return l.finish(ctx)
	})
	if err != nil {
		return Loaded{}, fmt.Errorf("store: load: %w", err)
	}
	// The planner knows nothing of rows copied in until it looks.
	if _, err := s.pool.Exec(ctx, `ANALYZE`); err != nil {
		return n, fmt.Errorf("store: load: analyze: %w", err)
	}
	return n, nil
}

// empty refuses a database that holds anything.
func empty(ctx context.Context, tx pgx.Tx) error {
	const something = `SELECT EXISTS (SELECT 1 FROM sessions)
		OR EXISTS (SELECT 1 FROM blocks)
		OR EXISTS (SELECT 1 FROM events)
		OR EXISTS (SELECT 1 FROM places)
		OR EXISTS (SELECT 1 FROM names)
		OR EXISTS (SELECT 1 FROM marks)`
	var held bool
	if err := tx.QueryRow(ctx, something).Scan(&held); err != nil {
		return err
	}
	if held {
		return ErrNotEmpty
	}
	return nil
}

// table is the rows of one table waiting to be copied in.
type table struct {
	name    string
	columns []string
	rows    [][]any
}

// The tables, in the order they are copied, sessions first since blocks
// and names refer to them.
const (
	intoSessions = iota
	intoBlocks
	intoEvents
	intoPlaces
	intoNames
	intoMarks
)

// copies are the tables, empty.
func copies() []*table {
	return []*table{
		{name: "sessions", columns: []string{"sid", "key", "platform",
			"native", "parent", "about", "about_title", "called",
			"title", "first_at", "last_at"}},
		{name: "blocks", columns: []string{"id", "sid", "size", "live",
			"results", "data"}},
		{name: "events", columns: []string{"id", "at", "block", "start",
			"length", "kind", "role", "ref", "medium"}},
		{name: "places", columns: []string{"event", "sid", "position",
			"line"}},
		{name: "names", columns: []string{"sid", "event", "position",
			"kind", "text"}},
		{name: "marks", columns: []string{"source", "mark"}},
	}
}

// loading is a Load inside its transaction.
type loading struct {
	tx     pgx.Tx
	copies []*table
	n      Loaded
	// held is about how many bytes wait to be copied.
	held int
	// open is the block being laid, of the number blocks, with so many
	// events in it.
	open   *block.Block
	of     BlockRow
	blocks int64
	live   int
}

// waits adds a row of so many bytes to a table.
func (l *loading) waits(into int, bytes int, row ...any) {
	t := l.copies[into]
	t.rows = append(t.rows, row)
	l.held += bytes
}

// take takes one row, and copies in what has gathered when it is much.
func (l *loading) take(ctx context.Context, row Row) error {
	switch r := row.(type) {
	case *SessionRow:
		l.n.Sessions++
		l.waits(intoSessions, len(r.About)+len(r.Key), r.ID, r.Key,
			r.Platform, r.Native, r.Parent, r.About, r.AboutTitle,
			r.Called, r.TitleNow, r.First, r.Last)
	case *EventRow:
		if err := l.event(r); err != nil {
			return err
		}
	case *NameRow:
		l.n.Names++
		l.waits(intoNames, len(r.Text), r.Session, r.Event, r.Position,
			r.Kind, r.Text)
	case *MarkRow:
		l.n.Marks++
		l.waits(intoMarks, len(r.Source)+len(r.Mark), r.Source, r.Mark)
	}
	waiting := 0
	for _, t := range l.copies {
		waiting = max(waiting, len(t.rows))
	}
	if l.held < loadBytes && waiting < loadRows {
		return nil
	}
	return l.copy(ctx)
}

// errNoBlock says an event came before any block was begun for it.
var errNoBlock = errors.New("store: an event in no block")

// event lays an event in its block and readies its rows. One that was lost
// is put where no block is, so that it reads as lost still.
func (l *loading) event(r *EventRow) error {
	l.n.Events++
	if r.Starts != nil {
		l.seal()
		l.begin(*r.Starts)
	}
	id, start := int64(0), 0
	switch {
	case r.Lost:
		l.n.Lost++
	case l.open == nil:
		return errNoBlock
	default:
		var fits bool
		if start, fits = l.open.Add(r.Data); !fits {
			l.seal()
			l.begin(l.of)
			start, _ = l.open.Add(r.Data)
		}
		l.live++
		id = l.blocks
	}
	l.waits(intoEvents, len(r.Ref)+48, r.ID, r.At, id, start, len(r.Data),
		r.Kind, r.Role, r.Ref, r.Medium)
	for _, p := range r.Places {
		l.n.Places++
		l.waits(intoPlaces, 32, r.ID, p.Session, p.Position, p.Line)
	}
	return nil
}

// begin opens a new block.
func (l *loading) begin(of BlockRow) {
	l.of, l.open = of, &block.Block{}
	l.blocks++
}

// seal readies the open block, if any event is in it.
func (l *loading) seal() {
	if l.open != nil && l.live > 0 {
		size, data := l.open.Size(), l.open.Frame()
		l.waits(intoBlocks, len(data), l.blocks, l.of.Session, size,
			l.live, l.of.Results, data)
	}
	l.open, l.live = nil, 0
}

// copy copies in what waits.
func (l *loading) copy(ctx context.Context) error {
	defer measure.Stage(ctx, "copy")()
	for _, t := range l.copies {
		if len(t.rows) == 0 {
			continue
		}
		_, err := l.tx.CopyFrom(ctx, pgx.Identifier{t.name}, t.columns,
			pgx.CopyFromRows(t.rows))
		if err != nil {
			return fmt.Errorf("into %s: %w", t.name, err)
		}
		clear(t.rows)
		t.rows = t.rows[:0]
	}
	l.held = 0
	return nil
}

// finish copies in the last, counts what was put and sets each table's
// next number past what it holds.
func (l *loading) finish(ctx context.Context) error {
	l.seal()
	if err := l.copy(ctx); err != nil {
		return err
	}
	err := stage(ctx, "count", func() error {
		_, err := l.tx.Exec(ctx, `INSERT INTO counts `+recounted)
		return err
	})
	if err != nil {
		return err
	}
	for _, next := range [][2]string{
		{"sessions", "sid"}, {"blocks", "id"}, {"events", "id"},
	} {
		table, column := next[0], next[1]
		_, err := l.tx.Exec(ctx, fmt.Sprintf(`SELECT setval(
			pg_get_serial_sequence('%s', '%s'),
			coalesce(max(%s), 0) + 1, false) FROM %s`,
			table, column, column, table))
		if err != nil {
			return err
		}
	}
	return nil
}
