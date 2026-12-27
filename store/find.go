package store

// Ways to an event from a short name for it.

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/cite"
)

// byRef reads the events whose refs lie in a range.
const byRef = `SELECT ` + fields + `
FROM events WHERE ref BETWEEN $1 AND $2 ORDER BY ref LIMIT $3`

// around finds, in each session holding an event, that event and its
// neighbours. An event that several of them hold is read once.
const around = `
WITH hit AS (SELECT sid, position FROM places WHERE event = $1),
near AS (
	SELECT n.* FROM hit h CROSS JOIN LATERAL (
		(SELECT event, sid, position FROM places p
		WHERE p.sid = h.sid AND (p.position, p.event) < (h.position, $1)
		ORDER BY p.position DESC, p.event DESC LIMIT $2)
		UNION ALL
		SELECT $1::bigint, h.sid, h.position
		UNION ALL
		(SELECT event, sid, position FROM places p
		WHERE p.sid = h.sid AND (p.position, p.event) > (h.position, $1)
		ORDER BY p.position, p.event LIMIT $2)) n),
once AS (
	SELECT DISTINCT ON (event) * FROM near ORDER BY event, sid)
SELECT ` + fields + ` FROM once JOIN events ON id = event
ORDER BY sid, position, id`

// onLine reads the events on one line of some sessions, each once.
const onLine = `SELECT ` + fields + ` FROM events
JOIN places p ON p.event = id
WHERE p.sid = ANY($1) AND p.line = $2 AND NOT EXISTS (
	SELECT 1 FROM places q WHERE q.event = p.event
	AND q.sid < p.sid AND q.sid = ANY($1) AND q.line = $2)
ORDER BY p.sid, p.position, id`

// Refs returns up to limit events whose ref begins with the prefix, in the
// order of their refs. A prefix is up to 32 hex digits, in lower case.
func (s *Store) Refs(
	ctx context.Context, prefix string, limit int,
) (got []Stored, err error) {
	ctx, m := measure.Begin(ctx, "store.refs")
	defer m.End(&err)
	low, high, err := refRange(prefix)
	if err != nil {
		return nil, fmt.Errorf("store: refs: %w", err)
	}
	got, err = s.read(ctx, byRef, low, high, max(limit, 0))
	return outcome("refs", got, err)
}

// refRange is the lowest and highest refs that begin with a prefix.
func refRange(prefix string) (low, high []byte, err error) {
	pad := refBytes*2 - len(prefix)
	if prefix == "" || pad < 0 || prefix != strings.ToLower(prefix) {
		const short = "%q is not the start of a ref"
		return nil, nil, fmt.Errorf(short, prefix)
	}
	low, err = hex.DecodeString(prefix + strings.Repeat("0", pad))
	if err != nil {
		return nil, nil, fmt.Errorf("%q is not hex: %w", prefix, err)
	}
	high, err = hex.DecodeString(prefix + strings.Repeat("f", pad))
	return low, high, err
}

// Around returns an event with up to events more on each side of it, by
// position, in every session that holds it. An unknown id is ErrNotFound.
func (s *Store) Around(
	ctx context.Context, id int64, events int,
) (got []Stored, err error) {
	ctx, m := measure.Begin(ctx, "store.around")
	defer m.End(&err)
	got, err = s.read(ctx, around, id, max(events, 0))
	if err != nil {
		return outcome("around", got, err)
	}
	if len(got) == 0 {
		return nil, fmt.Errorf("%w: id %d", ErrNotFound, id)
	}
	return got, nil
}

// Cited returns every event on the line a cite names. A cite keeps only the
// start of a long session id, so it can name a line in several sessions,
// and all are given. None is ErrNotFound.
func (s *Store) Cited(
	ctx context.Context, ref *cite.Ref,
) (got []Stored, err error) {
	ctx, m := measure.Begin(ctx, "store.cited")
	defer m.End(&err)
	err = s.view(ctx, func(tx pgx.Tx) error {
		sids, err := sessionsCited(ctx, tx, ref)
		if err != nil {
			return err
		}
		got, err = s.find(ctx, tx, onLine, sids, ref.Line())
		return err
	})
	if err != nil {
		return outcome("cited", got, err)
	}
	if len(got) == 0 {
		return nil, fmt.Errorf("%w: cite %s:%d",
			ErrNotFound, ref.Prefix(), ref.Line())
	}
	return got, nil
}

// byNative finds the sessions whose platform ids are in a range. A test
// plans it.
const byNative = `SELECT sid, native FROM sessions
	WHERE native >= $1 AND native < $2`

// sessionsCited are the sessions a cite can mean: those whose platform id
// begins as it does, and which vulture says it matches.
func sessionsCited(
	ctx context.Context, tx pgx.Tx, ref *cite.Ref,
) ([]int64, error) {
	defer measure.Stage(ctx, "sessions")()
	low := []byte(ref.Prefix())
	high := append([]byte(ref.Prefix()), 0xff)
	rows, err := tx.Query(ctx, byNative, low, high)
	if err != nil {
		return nil, err
	}
	var sids []int64
	var sid int64
	var native string
	at := &vulturev1.Cite{}
	at.SetLine(ref.Line())
	_, err = pgx.ForEachRow(rows, []any{&sid, into(&native)}, func() error {
		at.SetSession(native)
		if ref.Matches(at) {
			sids = append(sids, sid)
		}
		return nil
	})
	return sids, err
}
