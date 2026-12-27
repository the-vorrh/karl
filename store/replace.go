package store

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"iter"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// releasePlaces takes every place from a session and says which events it
// had held. Each leaves the count it was in, and is counted again under the
// holders that are left, if any. The statement sees the places as they were.
const releasePlaces = `
WITH gone AS (DELETE FROM places WHERE sid = $1 RETURNING event),
moved AS (
	SELECT ` + countedAs + `, (SELECT array_agg(p.sid ORDER BY p.sid)
		FROM places p WHERE p.event = gone.event) AS was
	FROM gone JOIN events e ON e.id = gone.event),
delta AS (
	SELECT was AS holders, day, kind, role, -1 AS d FROM moved
	UNION ALL
	SELECT array_remove(was, $1::bigint), day, kind, role, 1
	FROM moved WHERE cardinality(was) > 1),
kept AS (` + recount + `)
SELECT event FROM gone`

// storedAs finds the rows of events about to be given again, and whether
// any session still holds each.
const storedAs = `
SELECT e.id, e.ref, e.at, e.medium, e.block, e.start, e.length,
	EXISTS (SELECT 1 FROM places p WHERE p.event = e.id)
FROM events e WHERE e.ref = ANY($1)`

// dropUnheld removes those of the events that no session holds, and takes
// them from the counts of their blocks.
//
// Their bytes stay in a block that still holds a shared or unchanged event.
// That is accepted: rewriting it would move the events that remain.
const dropUnheld = `
WITH gone AS (
	DELETE FROM events WHERE id = ANY($1)
	AND NOT EXISTS (SELECT 1 FROM places WHERE event = events.id)
	RETURNING block)
UPDATE blocks SET live = live - g.n
FROM (SELECT block, count(*) AS n FROM gone GROUP BY block) g
WHERE blocks.id = g.block
RETURNING blocks.id, g.n`

// former is an event as it is stored now.
type former struct {
	// id is its row.
	id int64
	// ref stands for its key.
	ref []byte
	// at and medium are what its row says of it.
	at     pgtype.Timestamptz
	medium []byte
	// slot is where it is laid.
	slot slot
	// held says a session still holds it.
	held bool
}

// Replace makes the session hold exactly these items, as ReplaceFrom does.
func (s *Store) Replace(
	ctx context.Context, session stream.Session, items []stream.Item,
) error {
	_, err := s.ReplaceFrom(ctx, session, func(
		yield func(stream.Item, error) bool,
	) {
		for _, item := range items {
			if !yield(item, nil) {
				return
			}
		}
	})
	return err
}

// ReplaceFrom makes the session hold exactly the items, all or nothing. An
// event left with no holder is removed, and one that has changed is stored
// afresh under a new id. Either changes the generation. Of two items with
// one key, the first is the one.
//
// The items are read a batch at a time within one transaction, which holds
// the writers' lock, so a source must not pause for long. The first batch is
// read before it begins. An error from the items leaves all as it was.
//
// A changed event that another session holds is ErrShared. added is how
// many events were stored that were not before, as they are.
func (s *Store) ReplaceFrom(
	ctx context.Context, session stream.Session,
	items iter.Seq2[stream.Item, error],
) (added int, err error) {
	ctx, m := measure.Begin(ctx, "store.replace")
	defer m.End(&err)
	next, stop := iter.Pull2(batches(items, s.batch, chunkRows))
	defer stop()
	first, failed, more := next()
	// The session is checked before anything is begun.
	_, err = prepareAll(session, nil, 0, nil)
	if err = cmp.Or(err, failed); err == nil {
		in := &incoming{session: session, first: first, more: more,
			next: next}
		err = s.write(ctx, func(tx pgx.Tx) error {
			added, err = s.swap(ctx, tx, in)
			return err
		})
	}
	if err != nil {
		return 0, fmt.Errorf("store: replace %q: %w", session.Key, err)
	}
	s.grown(ctx, added)
	return added, nil
}

// incoming is a session being replaced: the batch in hand, and the rest.
type incoming struct {
	session stream.Session
	first   batch
	more    bool
	next    func() (batch, error, bool)
}

// swapping is a replace inside its transaction.
type swapping struct {
	s       *Store
	tx      pgx.Tx
	session stream.Session
	sid     int64
	// added counts new events, and changed those stored afresh.
	added   int
	changed int64
}

// swap is the body of ReplaceFrom. What the session held is released first
// and retired last, so that an event given again is never without it.
func (s *Store) swap(
	ctx context.Context, tx pgx.Tx, in *incoming,
) (int, error) {
	sid, err := enter(ctx, tx, in.session)
	if err != nil {
		return 0, err
	}
	var held []int64
	err = stage(ctx, "release", func() (err error) {
		held, err = release(ctx, tx, sid)
		return err
	})
	if err != nil {
		return 0, err
	}
	w := &swapping{s: s, tx: tx, session: in.session, sid: sid}
	if err := w.all(ctx, in); err != nil {
		return 0, err
	}
	return w.added, stage(ctx, "retire", func() error {
		return retire(ctx, tx, held, w.changed)
	})
}

// all stores every batch as it comes, and settles the names.
func (w *swapping) all(ctx context.Context, in *incoming) error {
	for now, more := in.first, in.more; more; {
		if err := w.take(ctx, now); err != nil {
			return err
		}
		var failed error
		if now, failed, more = in.next(); failed != nil {
			return failed
		}
	}
	// With nothing given, no batch has seen to them.
	if !in.more {
		return settleNames(ctx, w.tx, w.sid)
	}
	return nil
}

// take stores one batch.
func (w *swapping) take(ctx context.Context, b batch) error {
	given, err := placed(ctx, w.tx, w.sid, b.items)
	if err != nil {
		return err
	}
	events, err := readied(ctx, w.session, b.items, b.first, given)
	if err != nil {
		return err
	}
	err = stage(ctx, "discard", func() error {
		n, err := w.s.discard(ctx, w.tx, events)
		w.changed += n
		return err
	})
	if err != nil {
		return err
	}
	n, err := w.s.hold(ctx, w.tx, w.sid, events)
	w.added += n
	return err
}

// placedRefs finds which of the refs given a session has a place for. Its
// empty offset keeps it asked event by event: joined, Postgres reads every
// place the session has, for each batch of a replace.
const placedRefs = `SELECT e.ref FROM events e
WHERE e.ref = ANY($2) AND EXISTS (SELECT 1 FROM places p
	WHERE p.event = e.id AND p.sid = $1 OFFSET 0)`

// placed is the refs of those items the session has a place for already,
// which an earlier batch gave.
func placed(
	ctx context.Context, tx pgx.Tx, sid int64, items []stream.Item,
) (map[string]bool, error) {
	ref := func(i stream.Item) []byte { return refOf(i.Key) }
	refs := column(items, ref)
	found, err := tx.Query(ctx, placedRefs, sid, refs)
	if err != nil {
		return nil, err
	}
	have, err := pgx.CollectRows(found, pgx.RowTo[[]byte])
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(have))
	for _, ref := range have {
		known[string(ref)] = true
	}
	return known, nil
}

// release takes away a session's places, names and times, and returns the
// events it had held.
func release(ctx context.Context, tx pgx.Tx, sid int64) ([]int64, error) {
	for _, forget := range []string{
		`DELETE FROM names WHERE sid = $1`,
		`UPDATE sessions SET first_at = NULL, last_at = NULL
			WHERE sid = $1`,
	} {
		if _, err := tx.Exec(ctx, forget, sid); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(ctx, releasePlaces, sid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// discard removes the stored forms of events that have changed, so that
// they are stored again, and returns how many there were.
func (s *Store) discard(
	ctx context.Context, tx pgx.Tx, events []prepared,
) (int64, error) {
	var stale []int64
	for chunk := range slices.Chunk(events, s.chunk) {
		changed, err := s.changed(ctx, tx, chunk)
		if err != nil {
			return 0, err
		}
		stale = append(stale, changed...)
	}
	return remove(ctx, tx, stale)
}

// changed returns the rows of those events that are stored otherwise than
// they are now given.
func (s *Store) changed(
	ctx context.Context, tx pgx.Tx, chunk []prepared,
) ([]int64, error) {
	old, err := formerly(ctx, tx, chunk)
	if err != nil {
		return nil, err
	}
	given := make(map[string]prepared, len(chunk))
	for _, p := range chunk {
		given[string(p.ref)] = p
	}
	var stale []int64
	slots := column(old, func(f former) slot { return f.slot })
	name := func(i int) string { return eventName(old[i].id, old[i].ref) }
	err = s.unpack(ctx, tx, slots, name, func(
		i int, data []byte, damage error,
	) error {
		now := given[string(old[i].ref)]
		drop, err := judge(old[i], data, damage, now)
		if drop {
			stale = append(stale, old[i].id)
		}
		return err
	})
	return stale, err
}

// judge says whether the stored form of an event is to go, so that the one
// given is stored. A changed event that others hold is refused.
//
// What is damaged cannot be compared. Held by another session it is left,
// and otherwise it is stored afresh, which repairs it.
func judge(
	old former, data []byte, damage error, now prepared,
) (drop bool, err error) {
	same := false
	if damage == nil {
		same, damage = unchanged(old, data, now)
	}
	if damage != nil {
		return !old.held, nil
	}
	if same {
		return false, nil
	}
	return true, refuse(old)
}

// formerly reads the rows of the events that are stored already.
func formerly(
	ctx context.Context, tx pgx.Tx, chunk []prepared,
) ([]former, error) {
	refs := column(chunk, func(p prepared) []byte { return p.ref })
	rows, err := tx.Query(ctx, storedAs, refs)
	if err != nil {
		return nil, err
	}
	scan := func(row pgx.CollectableRow) (former, error) {
		var f former
		err := row.Scan(&f.id, &f.ref, &f.at, &f.medium,
			&f.slot.block, &f.slot.start, &f.slot.length, &f.held)
		return f, err
	}
	return pgx.CollectRows(rows, scan)
}

// unchanged reports whether an event is given as it is stored. The events
// are compared as messages when their bytes differ, since protobuf does not
// promise to write one message the same way twice.
func unchanged(old former, data []byte, now prepared) (bool, error) {
	timed := old.at.Valid == now.at.Valid
	same := timed && old.at.Time.Equal(now.at.Time) &&
		bytes.Equal(old.medium, now.medium)
	if !same || bytes.Equal(data, now.data) {
		return same, nil
	}
	was, is := &vulturev1.Event{}, &vulturev1.Event{}
	if err := proto.Unmarshal(data, was); err != nil {
		name := eventName(old.id, old.ref)
		return false, fmt.Errorf("%s: %w: %w", name, ErrDamaged, err)
	}
	err := proto.Unmarshal(now.data, is)
	return proto.Equal(was, is), err
}

// refuse stops a change to an event that others hold.
func refuse(f former) error {
	if f.held {
		return fmt.Errorf("%w: %s", ErrShared, eventName(f.id, f.ref))
	}
	return nil
}

// remove deletes those of the events that no session holds, drops any block
// left with none, and returns how many events went.
func remove(ctx context.Context, tx pgx.Tx, ids []int64) (int64, error) {
	rows, err := tx.Query(ctx, dropUnheld, ids)
	if err != nil {
		return 0, err
	}
	var blocks []int64
	var id, n, gone int64
	_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error {
		blocks, gone = append(blocks, id), gone+n
		return nil
	})
	if err != nil {
		return 0, err
	}
	const empty = `DELETE FROM blocks WHERE id = ANY($1) AND live = 0`
	_, err = tx.Exec(ctx, empty, blocks)
	return gone, err
}

// retire removes what Replace left without a holder, and changes the
// generation if anything at all was removed.
func retire(
	ctx context.Context, tx pgx.Tx, held []int64, changed int64,
) error {
	gone, err := remove(ctx, tx, held)
	if err != nil || changed+gone == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE generation SET n = n + 1`)
	return err
}
