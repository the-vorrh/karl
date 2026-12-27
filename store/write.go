package store

// A reader follows the table with After, so no id may ever appear below
// one it has already seen. A bare sequence cannot promise that, since the
// writer holding the lower id may be the last to commit.
//
// So a writer takes a lock before it draws any id, and keeps it to the end
// of its transaction. Postgres shows a commit to others before it lets go
// of its locks, so the next writer's ids are both higher and later.
//
// Writers therefore take turns, and readers never wait. A write that fails
// leaves a gap in the ids, which nothing fills afterwards. The same lock
// lets a writer add to a block knowing that no other is doing so.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// lockWriters queues behind every other writer of these tables. The events
// table's own number keeps the tables of two schemas apart.
const lockWriters = `SELECT
	pg_advisory_xact_lock($1, 'events'::regclass::oid::int)`

// enterSession records a session and what is known about it.
const enterSession = `
INSERT INTO sessions
	(key, platform, native, parent, about, about_title)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (key) DO UPDATE SET
	platform = excluded.platform, native = excluded.native,
	parent = excluded.parent, about = excluded.about,
	about_title = excluded.about_title
RETURNING sid`

// Put records the session, its new events and its places for them, all or
// nothing, and says how many events were new. A stored event and a held
// place are never changed, so putting again is harmless.
func (s *Store) Put(
	ctx context.Context, session stream.Session, items []stream.Item,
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
			return err
		})
	}
	if err != nil {
		return 0, fmt.Errorf("store: put %q: %w", session.Key, err)
	}
	s.grown(ctx, added)
	return added, nil
}

// write runs a change in a transaction that holds the writers' lock.
func (s *Store) write(ctx context.Context, change func(pgx.Tx) error) error {
	locked := func(tx pgx.Tx) error {
		done := measure.Stage(ctx, "lock")
		_, err := tx.Exec(ctx, lockWriters, lockSpace)
		done()
		if err != nil {
			return err
		}
		return change(tx)
	}
	return pgx.BeginTxFunc(ctx, s.pool, readCommitted, locked)
}

// readied readies the items, as a stage of the operation. The first of them
// is at the index given among the source's, and those whose refs are in
// given are left out.
func readied(
	ctx context.Context, session stream.Session, items []stream.Item,
	first int, given map[string]bool,
) ([]prepared, error) {
	defer measure.Stage(ctx, "prepare")()
	return prepareAll(session, items, first, given)
}

// enter records the session and returns the store's number for it.
func enter(
	ctx context.Context, tx pgx.Tx, session stream.Session,
) (int64, error) {
	known, err := aboutOf(ctx, tx, session.Key)
	if err != nil {
		return 0, err
	}
	about := merge(known, session.About)
	data, err := proto.Marshal(about)
	if err != nil {
		return 0, err
	}
	var sid int64
	err = tx.QueryRow(ctx, enterSession, []byte(session.Key),
		[]byte(session.Platform), []byte(about.GetId()),
		[]byte(about.GetParentSession()), data,
		[]byte(about.GetTitle())).Scan(&sid)
	return sid, err
}

// aboutOf reads what is already known about a session.
func aboutOf(
	ctx context.Context, tx pgx.Tx, key string,
) (*vulturev1.Session, error) {
	const read = `SELECT about FROM sessions WHERE key = $1`
	var data []byte
	err := tx.QueryRow(ctx, read, []byte(key)).Scan(&data)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	about := &vulturev1.Session{}
	return about, proto.Unmarshal(data, about)
}

// merge lays what a later reading knows over what was known. What the later
// one lacks is kept, and a parent once known is not forgotten.
func merge(known, now *vulturev1.Session) *vulturev1.Session {
	all, _ := proto.Clone(known).(*vulturev1.Session)
	if now == nil {
		return all
	}
	later, _ := proto.Clone(now).(*vulturev1.Session)
	to := all.ProtoReflect()
	type field = protoreflect.FieldDescriptor
	later.ProtoReflect().Range(func(f field, v protoreflect.Value) bool {
		to.Set(f, v)
		return true
	})
	if unknown := later.ProtoReflect().GetUnknown(); len(unknown) > 0 {
		to.SetUnknown(unknown)
	}
	if later.GetParentSession() == "" && known.HasParentSession() {
		all.SetParentSession(known.GetParentSession())
	}
	return all
}
