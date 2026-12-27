package serve

// What recall reads of who holds what, forwarded to the store.

import (
	"context"

	"github.com/the-vorrh/karl/store"
)

// Standing is the store's.
func (d *database) Standing(ctx context.Context) ([]store.Standing, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Standing, error) {
		return s.Standing(ctx)
	})
}

// Holdings is the store's.
func (d *database) Holdings(
	ctx context.Context, sessions []int64,
) (map[int64][]int64, error) {
	return with(ctx, d, func(s *store.Store) (map[int64][]int64, error) {
		return s.Holdings(ctx, sessions)
	})
}
