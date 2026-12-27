package store

// What the store tells of itself: the stages of what it does, and how much
// it holds.

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// held counts what is kept. Rows are Postgres's running count of those
// alive, kept as they are added and removed: close, not exact, and zero
// after a crash until the next vacuum. Sessions and names are counted.
//
// The bytes of a table include what is stored out of line, not its indexes.
const heldSizes = `
SELECT relname::text, n_live_tup FROM pg_stat_user_tables
	WHERE schemaname = current_schema() AND relname IN ('events', 'blocks')
UNION ALL SELECT 'sessions', count(*) FROM sessions
UNION ALL SELECT 'names', count(DISTINCT called) FROM sessions
	WHERE called <> ''
UNION ALL SELECT 'bytes.' || relname, pg_table_size(relid)
	FROM pg_stat_user_tables WHERE schemaname = current_schema()
UNION ALL SELECT 'bytes.' || indexrelname, pg_relation_size(indexrelid)
	FROM pg_stat_user_indexes WHERE schemaname = current_schema()`

// Sizes says how much the store holds, by name: events, blocks, sessions,
// names, and the bytes of each table and index. It reads no table of events,
// so it costs the same however many there are.
func (s *Store) Sizes(
	ctx context.Context,
) (sizes map[string]int64, err error) {
	ctx, m := measure.Begin(ctx, "store.sizes")
	defer m.End(&err)
	rows, err := s.pool.Query(ctx, heldSizes)
	if err != nil {
		return nil, fmt.Errorf("store: sizes: %w", err)
	}
	sizes = map[string]int64{}
	var name string
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&name, &n}, func() error {
		sizes[name] = n
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: sizes: %w", err)
	}
	return sizes, nil
}

// stage runs one part of an operation under its name.
func stage(ctx context.Context, name string, part func() error) error {
	defer measure.Stage(ctx, name)()
	return part()
}

// noteSpan tells a slow story which span was asked for.
func noteSpan(ctx context.Context, span stream.Span) {
	if measure.On(ctx) {
		measure.Note(ctx, "span", fmt.Sprintf("%+v", span))
	}
}
