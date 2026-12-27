package store

// A name is a vulture Name event, stored like any other. What it says is
// also kept by the session, since the names that hold must be read without
// unpacking blocks.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/the-vorrh/karl/measure"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// insertNames keeps each name event of a session at the position the
// session holds it.
const insertNames = `
INSERT INTO names (sid, event, position, kind, text)
SELECT p.sid, p.event, p.position, given.kind, given.text
FROM unnest($2::bytea[], $3::integer[], $4::bytea[])
	AS given (ref, kind, text)
JOIN events e ON e.ref = given.ref
JOIN places p ON p.event = e.id AND p.sid = $1
ON CONFLICT (sid, event) DO NOTHING`

// presentNames settles what a session is called: its last agent name, and
// its last custom title, or else generated one, or else what About says.
const presentNames = `
UPDATE sessions SET
	called = coalesce((SELECT text FROM names WHERE sid = $1
		AND kind = $2 ORDER BY position DESC, event DESC LIMIT 1), ''),
	title = coalesce((SELECT text FROM names WHERE sid = $1
		AND kind = $3 ORDER BY position DESC, event DESC LIMIT 1),
		(SELECT text FROM names WHERE sid = $1
		AND kind = $4 ORDER BY position DESC, event DESC LIMIT 1),
		about_title)
WHERE sid = $1`

// Named is one name that sessions are called now.
type Named struct {
	// Name is the name, exactly as given.
	Name string
	// Sessions is how many sessions have it, subagents apart.
	Sessions int
	// Subagents is how many subagents have it.
	Subagents int
	// First is when the earliest timed event of all those sessions
	// happened, or zero when none has a time.
	First time.Time
	// Last is when the latest one did.
	Last time.Time
}

// everyName lists the names that hold now. It reads only the sessions, so
// its cost does not grow with the events.
const everyName = `
SELECT called, count(*) FILTER (WHERE parent = ''),
	count(*) FILTER (WHERE parent <> ''), min(first_at), max(last_at)
FROM sessions WHERE called <> ''
GROUP BY called ORDER BY called`

// christen keeps the names among a chunk of a session's events.
func christen(
	ctx context.Context, tx pgx.Tx, sid int64, chunk []prepared,
) error {
	unnamed := func(p prepared) bool { return p.name == nil }
	given := slices.DeleteFunc(slices.Clone(chunk), unnamed)
	if len(given) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, insertNames, sid,
		column(given, func(p prepared) []byte { return p.ref }),
		column(given, func(p prepared) int32 {
			return int32(p.name.GetKind())
		}),
		column(given, func(p prepared) []byte {
			return []byte(p.name.GetText())
		}))
	return err
}

// settleNames copies the names that hold now onto the session.
func settleNames(ctx context.Context, tx pgx.Tx, sid int64) error {
	_, err := tx.Exec(ctx, presentNames, sid,
		int32(vulturev1.NameKind_NAME_KIND_AGENT),
		int32(vulturev1.NameKind_NAME_KIND_CUSTOM_TITLE),
		int32(vulturev1.NameKind_NAME_KIND_AI_TITLE))
	return err
}

// Names returns each name that sessions are called now, once, in the order
// of its bytes. Names that differ only in case are different names.
func (s *Store) Names(ctx context.Context) (got []Named, err error) {
	ctx, m := measure.Begin(ctx, "store.names")
	defer m.End(&err)
	rows, err := s.pool.Query(ctx, everyName)
	if err == nil {
		got, err = pgx.CollectRows(rows, scanNamed)
	}
	if err != nil {
		return nil, fmt.Errorf("store: names: %w", err)
	}
	return got, nil
}

// scanNamed reads one row of everyName.
func scanNamed(row pgx.CollectableRow) (Named, error) {
	var n Named
	var first, last pgtype.Timestamptz
	err := row.Scan(into(&n.Name), &n.Sessions, &n.Subagents, &first, &last)
	n.First, n.Last = first.Time.UTC(), last.Time.UTC()
	return n, err
}
