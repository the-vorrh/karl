package store

import (
	"context"
	"encoding/hex"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store/internal/block"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// fields are the columns of an event's row, in the order scan reads them.
const fields = `id, ref, at, medium, block, start, length`

// byID picks the wanted ids in the order they were wanted.
const byID = `SELECT ` + fields + `
FROM unnest($1::bigint[]) WITH ORDINALITY AS want (wanted, n)
JOIN events ON events.id = want.wanted
ORDER BY want.n`

// afterID reads on from where a follower stopped.
const afterID = `SELECT ` + fields + `
FROM events WHERE id > $1 ORDER BY id LIMIT $2`

// afterKinds does so for some kinds of event.
const afterKinds = `SELECT ` + fields + `
FROM events WHERE id > $1 AND kind = ANY($3) ORDER BY id LIMIT $2`

// holds reads who holds each of some events, and what they are called.
const holds = `
SELECT p.event, p.sid, p.position, p.line, s.key, s.platform, s.about,
	s.called, s.title
FROM places p JOIN sessions s USING (sid)
WHERE p.event = ANY($1)
ORDER BY p.event, p.sid`

// slot is where an event is laid.
type slot struct {
	// block is the block's row.
	block int64
	// start and length say which of its bytes are the event.
	start, length int
}

// entry is an event's row: what it says, and where the rest is.
type entry struct {
	// stored is what the row says.
	stored Stored
	// slot is where the event is.
	slot slot
}

// eventName is how an error says which event it means.
func eventName(id int64, ref []byte) string {
	return fmt.Sprintf("event %s (id %d)", hex.EncodeToString(ref), id)
}

// Get returns the events with these ids, in the order asked. An id that is
// not stored, or no longer is, gives ErrNotFound.
func (s *Store) Get(
	ctx context.Context, ids []int64,
) (got []Stored, err error) {
	ctx, m := measure.Begin(ctx, "store.get")
	defer m.End(&err)
	got, err = s.read(ctx, byID, ids)
	if err != nil {
		return outcome("get", got, err)
	}
	for i, id := range ids {
		if i >= len(got) || got[i].ID != id {
			return nil, fmt.Errorf("%w: id %d", ErrNotFound, id)
		}
	}
	return got, nil
}

// afterBytes is about how much one answer of After holds.
const afterBytes = 1 << 20

// After returns up to limit events with ids above id, lowest first, of the
// kinds asked for, or of every kind when none is. No event will later
// appear at or below the last id it returned.
//
// It gives fewer than limit when they are large, but at least one if there
// is any, so only an empty answer says there are no more.
//
// Events can be removed, so a follower reads Generation before it reads
// on, and starts again from nothing when that has changed.
func (s *Store) After(
	ctx context.Context, id int64, limit int, kinds ...stream.Kind,
) (got []Stored, err error) {
	ctx, m := measure.Begin(ctx, "store.after")
	defer m.End(&err)
	sql, args := afterID, []any{id, max(limit, 0)}
	if len(kinds) > 0 {
		sql, args = afterKinds, append(args, numbers(kinds))
	}
	err = s.view(ctx, func(tx pgx.Tx) error {
		entries, err := entriesOf(ctx, tx, sql, args...)
		if err == nil {
			got, err = s.filled(ctx, tx, within(entries, s.after))
		}
		return err
	})
	return outcome("after", got, err)
}

// within is the first of the rows whose events come to no more than so many
// bytes, and one at least.
func within(entries []entry, bytes int) []entry {
	sum := 0
	for i, e := range entries {
		sum += e.slot.length
		if i > 0 && sum > bytes {
			return entries[:i]
		}
	}
	return entries
}

// numbers are the numbers rows hold for some kinds or roles.
func numbers[T ~int32](of []T) []int32 {
	return column(of, func(v T) int32 { return int32(v) })
}

// Generation changes whenever events are removed. It starts at a random
// number, so that a database made again is not taken for the old one.
//
// It is only to be compared for equality with an earlier reading.
func (s *Store) Generation(ctx context.Context) (n int64, err error) {
	ctx, m := measure.Begin(ctx, "store.generation")
	defer m.End(&err)
	err = s.pool.QueryRow(ctx, `SELECT n FROM generation`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: generation: %w", err)
	}
	return n, nil
}

// view runs a read against one unchanging picture of the database.
func (s *Store) view(ctx context.Context, look func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, snapshot, look)
}

// read runs one select of fields, and fills in what it gave.
func (s *Store) read(
	ctx context.Context, sql string, args ...any,
) (got []Stored, err error) {
	err = s.view(ctx, func(tx pgx.Tx) error {
		got, err = s.find(ctx, tx, sql, args...)
		return err
	})
	return got, err
}

// find reads rows, then their holders and events from the same picture.
func (s *Store) find(
	ctx context.Context, tx pgx.Tx, sql string, args ...any,
) ([]Stored, error) {
	entries, err := entriesOf(ctx, tx, sql, args...)
	if err != nil {
		return nil, err
	}
	return s.filled(ctx, tx, entries)
}

// entriesOf reads the rows one select of fields gives.
func entriesOf(
	ctx context.Context, tx pgx.Tx, sql string, args ...any,
) ([]entry, error) {
	defer measure.Stage(ctx, "rows")()
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// filled adds to rows their holders and events.
func (s *Store) filled(
	ctx context.Context, tx pgx.Tx, entries []entry,
) ([]Stored, error) {
	measure.Add(ctx, "rows", int64(len(entries)))
	got := column(entries, func(e entry) Stored { return e.stored })
	var damage Damage
	done := measure.Stage(ctx, "holders")
	err := attach(ctx, tx, got, &damage)
	done()
	if err != nil {
		return nil, err
	}
	slots := column(entries, func(e entry) slot { return e.slot })
	if err := s.fill(ctx, tx, got, slots, &damage); err != nil {
		return nil, err
	}
	if damage.first != nil {
		return damage.sound(got), &damage
	}
	return got, nil
}

// scan reads one row of fields.
func scan(row pgx.CollectableRow) (entry, error) {
	var e entry
	var ref []byte
	var at pgtype.Timestamptz
	err := row.Scan(&e.stored.ID, &ref, &at, into(&e.stored.Medium),
		&e.slot.block, &e.slot.start, &e.slot.length)
	e.stored.Ref, e.stored.Time = hex.EncodeToString(ref), at.Time.UTC()
	return e, err
}

// fill unpacks each event and gives its cite its first holder's session and
// line. What cannot be read is noted, and the rest are filled.
func (s *Store) fill(
	ctx context.Context, tx pgx.Tx,
	got []Stored, slots []slot, damage *Damage,
) error {
	name := func(i int) string {
		return fmt.Sprintf("event %s (id %d)", got[i].Ref, got[i].ID)
	}
	return s.unpack(ctx, tx, slots, name, func(
		i int, data []byte, why error,
	) error {
		event := &vulturev1.Event{}
		if why == nil {
			if err := proto.Unmarshal(data, event); err != nil {
				const bad = "%s: %w: %w"
				why = fmt.Errorf(bad, name(i), ErrDamaged, err)
			}
		}
		if why != nil {
			damage.add(got[i].ID, why)
			return nil
		}
		if len(got[i].Held) > 0 {
			restore(event, got[i].Held[0])
		}
		got[i].Event = event
		return nil
	})
}

// visitor is given the bytes of one slot, or what is wrong with them.
type visitor func(i int, data []byte, damage error) error

// unpack unpacks each block the slots are in once, and visits each slot.
// Only one block is held unpacked at a time. What is damaged is visited
// too, with an error that says which event it was.
func (s *Store) unpack(
	ctx context.Context, tx pgx.Tx, slots []slot,
	name func(int) string, visit visitor,
) error {
	within := map[int64][]int{}
	var ids []int64
	for i, sl := range slots {
		if within[sl.block] == nil {
			ids = append(ids, sl.block)
		}
		within[sl.block] = append(within[sl.block], i)
	}
	const read = `SELECT id, size, data FROM blocks WHERE id = ANY($1)`
	fetch := measure.Stage(ctx, "fetch")
	rows, err := tx.Query(ctx, read, ids)
	if err != nil {
		return err
	}
	var id int64
	var size int
	var data pgtype.DriverBytes
	_, err = pgx.ForEachRow(rows, []any{&id, &size, &data}, func() error {
		wanted := within[id]
		delete(within, id)
		s.blocksRead.Add(1)
		fetch()
		defer func() { fetch = measure.Stage(ctx, "fetch") }()
		measure.Add(ctx, "blocks", 1)
		measure.Add(ctx, "bytes", int64(len(data)))
		defer measure.Stage(ctx, "unpack")()
		return each(data, size, slots, wanted, name, visit)
	})
	fetch()
	if err != nil {
		return err
	}
	return missing(ids, within, name, visit)
}

// missing visits the slots of the blocks that were not there.
func missing(
	ids []int64, within map[int64][]int,
	name func(int) string, visit visitor,
) error {
	for _, id := range ids {
		for _, i := range within[id] {
			const gone = "%s: %w: block %d is missing"
			damage := fmt.Errorf(gone, name(i), ErrDamaged, id)
			if err := visit(i, nil, damage); err != nil {
				return err
			}
		}
	}
	return nil
}

// each unpacks one block and visits the slots wanted of it.
func each(
	frame []byte, size int, slots []slot, wanted []int,
	name func(int) string, visit visitor,
) error {
	b, broken := block.Open(frame, size)
	for _, i := range wanted {
		var data []byte
		damage := broken
		if damage == nil {
			data, damage = b.At(slots[i].start, slots[i].length)
		}
		if damage != nil {
			damage = fmt.Errorf("%s: %w", name(i), damage)
		}
		if err := visit(i, data, damage); err != nil {
			return err
		}
	}
	return nil
}

// attach fills in who holds each event, noting those with a holder that
// cannot be read.
func attach(
	ctx context.Context, tx pgx.Tx, got []Stored, damage *Damage,
) error {
	ids := make([]int64, len(got))
	where := map[int64][]int{}
	for i, s := range got {
		ids[i] = s.ID
		where[s.ID] = append(where[s.ID], i)
	}
	rows, err := tx.Query(ctx, holds, ids)
	if err != nil {
		return err
	}
	abouts := map[int64]*vulturev1.Session{}
	var id, sid int64
	var h Held
	var about []byte
	row := targets(&id, &sid, &h, &about)
	_, err = pgx.ForEachRow(rows, row, func() error {
		var why error
		h.Session.About, why = known(abouts, sid, about)
		if why != nil {
			for _, i := range where[id] {
				damage.add(got[i].ID, why)
			}
			return nil
		}
		for _, i := range where[id] {
			got[i].Held = append(got[i].Held, h)
		}
		return nil
	})
	return err
}

// targets is where one row of holds is scanned to.
func targets(id, sid *int64, h *Held, about *[]byte) []any {
	return []any{id, sid, &h.Position, &h.Line, into(&h.Session.Key),
		into(&h.Session.Platform), about, into(&h.Name), into(&h.Title)}
}

// known is what is said about a session, unpacked once for each.
func known(
	abouts map[int64]*vulturev1.Session, sid int64, data []byte,
) (*vulturev1.Session, error) {
	if about := abouts[sid]; about != nil {
		return about, nil
	}
	about := &vulturev1.Session{}
	if err := proto.Unmarshal(data, about); err != nil {
		const bad = "about session %d: %w: %w"
		return nil, fmt.Errorf(bad, sid, ErrDamaged, err)
	}
	abouts[sid] = about
	return about, nil
}

// text scans a bytea column into a string of any named kind.
type text[T ~string] struct {
	// to is where the string goes.
	to *T
}

// ScanBytes copies the bytes, which the driver goes on to reuse.
func (t text[T]) ScanBytes(b []byte) error {
	*t.to = T(b)
	return nil
}

// into is the scan target that fills the string at to.
func into[T ~string](to *T) text[T] {
	return text[T]{to: to}
}
