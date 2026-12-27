package store

// For a reader that keeps who holds what. Following events cannot tell it
// that a session holds events long stored, or has a new parent or name, nor
// does the generation. But every Put and Replace writes the session's row.

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
)

// Standing is a session as its row has it now.
type Standing struct {
	// ID is the store's number for it.
	ID int64
	// Key, Platform, Native and Parent are as the last reading gave them,
	// with a parent once known kept. Parent is the native id of the session
	// that started it, or empty.
	Key, Platform, Native, Parent string
	// Called is its name now, or empty.
	Called string
	// Mark changes whenever the row is written, which every Put and
	// Replace of the session does. It is only to be compared for equality.
	Mark uint32
}

// standing reads every session. A row's xmin is the transaction that last
// wrote it.
const standing = `
SELECT sid, key, platform, native, parent, called, xmin FROM sessions`

// holdings reads what some sessions hold.
const holdings = `
SELECT sid, array_agg(event ORDER BY event) FROM places
WHERE sid = ANY($1) GROUP BY sid`

// Standing returns every session. It reads only the sessions, so its cost
// does not grow with the events.
func (s *Store) Standing(ctx context.Context) (got []Standing, err error) {
	ctx, m := measure.Begin(ctx, "store.standing")
	defer m.End(&err)
	rows, err := s.pool.Query(ctx, standing)
	if err == nil {
		got, err = pgx.CollectRows(rows, scanStanding)
	}
	if err != nil {
		return nil, fmt.Errorf("store: standing: %w", err)
	}
	measure.Add(ctx, "rows", int64(len(got)))
	return got, nil
}

// scanStanding reads one row of standing.
func scanStanding(row pgx.CollectableRow) (Standing, error) {
	var st Standing
	err := row.Scan(&st.ID, into(&st.Key), into(&st.Platform),
		into(&st.Native), into(&st.Parent), into(&st.Called), &st.Mark)
	return st, err
}

// Holdings returns the ids of the events each of the sessions holds, lowest
// first. A session that holds none is not among them.
func (s *Store) Holdings(
	ctx context.Context, sessions []int64,
) (held map[int64][]int64, err error) {
	ctx, m := measure.Begin(ctx, "store.holdings")
	defer m.End(&err)
	measure.Add(ctx, "asked", int64(len(sessions)))
	rows, err := s.pool.Query(ctx, holdings, sessions)
	if err != nil {
		return nil, fmt.Errorf("store: holdings: %w", err)
	}
	held = make(map[int64][]int64, len(sessions))
	var sid int64
	var events []int64
	_, err = pgx.ForEachRow(rows, []any{&sid, &events}, func() error {
		held[sid], events = events, nil
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: holdings: %w", err)
	}
	return held, nil
}
