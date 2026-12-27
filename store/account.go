package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
)

// The count of the events under the refs $2 that a session holds begins
// from the refs, and finds each one's place by its key. Begun from the
// session it read every event held there, seconds for a long one; an offset
// of none keeps the two from being joined that way. A test plans both.
//
// The session's number is from a subquery both times, so it is not planned
// for: one newer than the statistics looked empty, and was walked instead.
const (
	heldFrom = `SELECT count(*) FROM events e CROSS JOIN LATERAL
		(SELECT FROM places p WHERE p.event = e.id AND p.sid = `
	heldTo = ` OFFSET 0) here WHERE e.ref = ANY($2)`
	// heldByKey is of the session with the key $1, and heldBySid of that
	// numbered $1.
	heldByKey = heldFrom + `(SELECT sid FROM sessions WHERE key = $1)` +
		heldTo
	heldBySid = heldFrom + `(SELECT $1::bigint)` + heldTo
)

// Held counts the events under the keys that a session holds, so that a
// writer can see that what it gave is there.
func (s *Store) Held(
	ctx context.Context, session string, keys []string,
) (n int64, err error) {
	ctx, m := measure.Begin(ctx, "store.held")
	defer m.End(&err)
	refs := make([][]byte, len(keys))
	for i, key := range keys {
		refs[i] = refOf(key)
	}
	err = s.pool.QueryRow(ctx, heldByKey, []byte(session), refs).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: held: %w", err)
	}
	return n, nil
}

// Marked returns every mark whose name begins with a prefix, by name.
func (s *Store) Marked(
	ctx context.Context, prefix string,
) (marks map[string]string, err error) {
	ctx, m := measure.Begin(ctx, "store.marked")
	defer m.End(&err)
	// Names are bytes, and those with a prefix lie between it and the
	// prefix with a last byte that no name holds.
	const read = `SELECT source, mark FROM marks
		WHERE source >= $1 AND source < $2`
	end := append([]byte(prefix), 0xff)
	rows, err := s.pool.Query(ctx, read, []byte(prefix), end)
	marks = map[string]string{}
	var source, mark []byte
	if err == nil {
		_, err = pgx.ForEachRow(rows, []any{&source, &mark},
			func() error {
				marks[string(source)] = string(mark)
				return nil
			})
	}
	if err != nil {
		return nil, fmt.Errorf("store: marked: %w", err)
	}
	return marks, nil
}
