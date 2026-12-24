package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/janearc/karl/measure"
)

// Mark returns where a source was last read to, or "" if it never was.
func (s *Store) Mark(
	ctx context.Context, source string,
) (mark string, err error) {
	ctx, m := measure.Begin(ctx, "store.mark")
	defer m.End(&err)
	const read = `SELECT mark FROM marks WHERE source = $1`
	err = s.pool.QueryRow(ctx, read, []byte(source)).Scan(into(&mark))
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: mark: %w", err)
	}
	return mark, nil
}

// SetMark records where a source has been read to, replacing any earlier
// mark. It is separate from Put, so set it only after Put has succeeded.
func (s *Store) SetMark(
	ctx context.Context, source, mark string,
) (err error) {
	ctx, m := measure.Begin(ctx, "store.setmark")
	defer m.End(&err)
	const write = `INSERT INTO marks VALUES ($1, $2)
		ON CONFLICT (source) DO UPDATE SET mark = excluded.mark`
	_, err = s.pool.Exec(ctx, write, []byte(source), []byte(mark))
	if err != nil {
		return fmt.Errorf("store: set mark: %w", err)
	}
	return nil
}
