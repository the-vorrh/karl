package store

// New events are laid in blocks, a session's in the order given. Results go
// in blocks of their own: they are most of the bytes, and reading what was
// said must not unpack them.
//
// Each sort adds to the session's last block of that sort while it has
// room, so many small writes leave the blocks one large write would.

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store/internal/block"
	"github.com/the-vorrh/karl/stream"
)

// chunkRows bounds how many events one message to the server carries. A
// store may be given less, so that a test reaches several chunks with few.
const chunkRows = 1000

// openBlock is a block being added to.
type openBlock struct {
	// id is its row, or zero until it has one.
	id int64
	// results says it holds results.
	results bool
	// block is the bytes, until they are written.
	block *block.Block
	// added is how many events this write has laid in it.
	added int
}

// insertEvents adds a chunk of rows in one statement, in the order given,
// which is the order their ids take.
const insertEvents = `
INSERT INTO events
	(ref, at, kind, role, medium, block, start, length)
SELECT ref, at, kind, role, medium, block, start, length
FROM unnest($1::bytea[], $2::timestamptz[], $3::integer[],
	$4::integer[], $5::bytea[], $6::bigint[], $7::int[], $8::int[])
	WITH ORDINALITY AS batch
	(ref, at, kind, role, medium, block, start, length, n)
ORDER BY n`

// newPlaces gives a session its place for each event of a chunk that was
// not stored before this write. Nothing else can hold those, so they are
// counted apart, all at once.
const newPlaces = `
INSERT INTO places (event, sid, position, line)
SELECT events.id, $1, position, line
FROM unnest($2::bytea[], $3::bigint[], $4::bigint[])
	WITH ORDINALITY AS batch (ref, position, line, n)
JOIN events USING (ref)
ORDER BY n
ON CONFLICT (event, sid) DO NOTHING`

// insertPlaces does the same for events that were stored already, and
// counts them under their new holders. An event that others held is taken
// from the count it was in. The statement sees the places as they were
// before it, so was has the holders without $1.
//
// It costs a few times what newPlaces does, mostly in being planned.
const insertPlaces = `
WITH given AS (
	SELECT e.id, position, line, ` + countedAs + `
	FROM unnest($2::bytea[], $3::bigint[], $4::bigint[])
		WITH ORDINALITY AS batch (ref, position, line, n)
	JOIN events e USING (ref)
	ORDER BY n),
new AS (
	INSERT INTO places (event, sid, position, line)
	SELECT id, $1, position, line FROM given
	ON CONFLICT (event, sid) DO NOTHING
	RETURNING event),
moved AS (
	SELECT g.day, g.kind, g.role, (SELECT array_agg(p.sid ORDER BY p.sid)
		FROM places p WHERE p.event = new.event) AS was
	FROM new JOIN given g ON g.id = new.event),
delta AS (
	SELECT was AS holders, day, kind, role, -1 AS d
	FROM moved WHERE was IS NOT NULL
	UNION ALL
	SELECT CASE WHEN was IS NULL THEN ARRAY[$1::bigint] ELSE
		ARRAY(SELECT unnest(was || $1::bigint) ORDER BY 1) END,
		day, kind, role, 1
	FROM moved)` + recount

// stretch widens the times a session covers to take in the events of a
// chunk, all of which it now holds. Null times are passed over.
//
// The times are read first. Asked for the least time of some refs outright,
// Postgres walks every event in time order until it meets one.
const stretch = `
WITH mine AS MATERIALIZED (SELECT at FROM events WHERE ref = ANY($2))
UPDATE sessions SET first_at = least(first_at, t.lo),
	last_at = greatest(last_at, t.hi)
FROM (SELECT min(at) AS lo, max(at) AS hi FROM mine) t
WHERE sid = $1`

// hold stores those of a session's events that are new, gives it its places
// and names, and counts the new ones.
func (s *Store) hold(
	ctx context.Context, tx pgx.Tx, sid int64, events []prepared,
) (int, error) {
	var fresh []*prepared
	err := stage(ctx, "find", func() (err error) {
		fresh, err = unstored(ctx, tx, events)
		return err
	})
	if err == nil {
		err = stage(ctx, "lay", func() error {
			return lay(ctx, tx, sid, fresh)
		})
	}
	if err == nil {
		err = s.insert(ctx, tx, fresh)
	}
	if err == nil {
		err = s.places(ctx, tx, sid, events)
	}
	if err == nil {
		err = stage(ctx, "count", func() error {
			return countNew(ctx, tx, sid, fresh)
		})
	}
	if err != nil {
		return 0, err
	}
	measure.Add(ctx, "events", int64(len(events)))
	measure.Add(ctx, "added", int64(len(fresh)))
	return len(fresh), stage(ctx, "names", func() error {
		return settleNames(ctx, tx, sid)
	})
}

// insert adds the rows of the new events.
func (s *Store) insert(
	ctx context.Context, tx pgx.Tx, fresh []*prepared,
) error {
	defer measure.Stage(ctx, "insert")()
	for chunk := range slices.Chunk(fresh, s.chunk) {
		_, err := tx.Exec(ctx, insertEvents, rows(chunk)...)
		if err != nil {
			return err
		}
	}
	return nil
}

// places gives the session its places, a chunk at a time.
func (s *Store) places(
	ctx context.Context, tx pgx.Tx, sid int64, events []prepared,
) error {
	defer measure.Stage(ctx, "places")()
	for chunk := range slices.Chunk(events, s.chunk) {
		if err := place(ctx, tx, sid, chunk); err != nil {
			return err
		}
	}
	return nil
}

// storedRefs finds which of the refs given are stored. A test plans it.
const storedRefs = `SELECT ref FROM events WHERE ref = ANY($1)`

// unstored picks out the events whose refs are not stored.
func unstored(
	ctx context.Context, tx pgx.Tx, events []prepared,
) ([]*prepared, error) {
	refs := column(events, func(p prepared) []byte { return p.ref })
	found, err := tx.Query(ctx, storedRefs, refs)
	if err != nil {
		return nil, err
	}
	stored, err := pgx.CollectRows(found, pgx.RowTo[[]byte])
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(stored))
	for _, ref := range stored {
		known[string(ref)] = true
	}
	var fresh []*prepared
	for i := range events {
		if !known[string(events[i].ref)] {
			events[i].fresh = true
			fresh = append(fresh, &events[i])
		}
	}
	return fresh, nil
}

// lay puts each new event in a block, and writes the blocks.
func lay(
	ctx context.Context, tx pgx.Tx, sid int64, fresh []*prepared,
) error {
	var open [2]*openBlock
	for _, p := range fresh {
		sort := 0
		if stream.Kind(p.kind) == stream.Result {
			sort = 1
		}
		var err error
		open[sort], err = room(ctx, tx, sid, open[sort], p)
		if err != nil {
			return err
		}
	}
	for _, b := range open {
		if err := flush(ctx, tx, sid, b); err != nil {
			return err
		}
	}
	return nil
}

// room lays one event in the open block of its sort, starting from the
// session's last, or in a new one when that is full. It returns the open
// block.
func room(
	ctx context.Context, tx pgx.Tx, sid int64, b *openBlock, p *prepared,
) (*openBlock, error) {
	results := stream.Kind(p.kind) == stream.Result
	if b == nil {
		var err error
		b, err = lastBlock(ctx, tx, sid, results, p.length)
		if err != nil {
			return nil, err
		}
	}
	start, fits := b.block.Add(p.data)
	if !fits {
		if err := flush(ctx, tx, sid, b); err != nil {
			return nil, err
		}
		b = &openBlock{results: results, block: &block.Block{}}
		start, _ = b.block.Add(p.data)
	}
	b.added++
	p.block, p.start, p.data = b, start, nil
	return b, nil
}

// lastBlock opens the session's last block of one sort, if it can take an
// event of this length and will unpack, and otherwise a new one.
func lastBlock(
	ctx context.Context, tx pgx.Tx, sid int64, results bool, length int,
) (*openBlock, error) {
	const read = `SELECT id, size, data FROM blocks
		WHERE sid = $1 AND results = $2 ORDER BY id DESC LIMIT 1`
	b := &openBlock{results: results, block: &block.Block{}}
	var id int64
	var size int
	var data []byte
	err := tx.QueryRow(ctx, read, sid, results).Scan(&id, &size, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, nil
	}
	if err != nil || size+length > block.Limit {
		return b, err
	}
	last, err := block.Open(data, size)
	if err != nil {
		// New history is worth more than a tidy block. The damaged
		// one is left as it is, and its events still say so when read.
		return b, nil
	}
	b.id, b.block = id, last
	return b, nil
}

// flush writes a block that has had events laid in it, and lets its bytes
// go. A new block gets its id here.
func flush(ctx context.Context, tx pgx.Tx, sid int64, b *openBlock) error {
	if b == nil || b.added == 0 {
		return nil
	}
	const grow = `UPDATE blocks SET size = $2, live = live + $3, data = $4
		WHERE id = $1`
	const start = `INSERT INTO blocks (sid, size, live, results, data)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`
	size, data := b.block.Size(), b.block.Frame()
	b.block = nil
	measure.Add(ctx, "blocks", 1)
	measure.Add(ctx, "bytes", int64(len(data)))
	if b.id != 0 {
		_, err := tx.Exec(ctx, grow, b.id, size, b.added, data)
		return err
	}
	return tx.QueryRow(ctx, start, sid, size, b.added, b.results, data).
		Scan(&b.id)
}

// rows turns new events on their side, in the order insertEvents takes.
func rows(chunk []*prepared) []any {
	type p = *prepared
	return []any{
		column(chunk, func(e p) []byte { return e.ref }),
		column(chunk, func(e p) pgtype.Timestamptz { return e.at }),
		column(chunk, func(e p) int32 { return e.kind }),
		column(chunk, func(e p) pgtype.Int4 { return e.role }),
		column(chunk, func(e p) []byte { return e.medium }),
		column(chunk, func(e p) int64 { return e.block.id }),
		column(chunk, func(e p) int { return e.start }),
		column(chunk, func(e p) int { return e.length }),
	}
}

// place gives the session its places for a chunk, and keeps its times and
// the names the chunk gives.
func place(
	ctx context.Context, tx pgx.Tx, sid int64, chunk []prepared,
) error {
	refs := column(chunk, func(p prepared) []byte { return p.ref })
	stored := func(p prepared) bool { return !p.fresh }
	for statement, of := range map[string]func(prepared) bool{
		newPlaces:    stored,
		insertPlaces: func(p prepared) bool { return !stored(p) },
	} {
		err := placeThose(ctx, tx, statement, sid, chunk, of)
		if err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, stretch, sid, refs); err != nil {
		return err
	}
	return christen(ctx, tx, sid, chunk)
}

// placeThose runs a statement of places on what is left of a chunk once
// those not for it are taken out, if anything is.
func placeThose(
	ctx context.Context, tx pgx.Tx, statement string, sid int64,
	chunk []prepared, not func(prepared) bool,
) error {
	some := slices.DeleteFunc(slices.Clone(chunk), not)
	if len(some) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, statement, sid,
		column(some, func(p prepared) []byte { return p.ref }),
		column(some, func(p prepared) int64 { return p.position }),
		column(some, func(p prepared) int64 { return p.line }))
	return err
}

// column takes one value from each of a slice.
func column[F, T any](from []F, of func(F) T) []T {
	values := make([]T, len(from))
	for i, f := range from {
		values[i] = of(f)
	}
	return values
}
