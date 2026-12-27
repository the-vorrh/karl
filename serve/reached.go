package serve

import (
	"context"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// PutReached is the store's.
func (d *database) PutReached(ctx context.Context, session stream.Session,
	items []stream.Item, reach stream.Reach) (int, error) {
	return with(ctx, d, func(s *store.Store) (int, error) {
		return s.PutReached(ctx, session, items, reach)
	})
}

// Reached is the store's.
func (d *database) Reached(ctx context.Context,
	copy string) ([]byte, error) {
	return with(ctx, d, func(s *store.Store) ([]byte, error) {
		return s.Reached(ctx, copy)
	})
}

// Forget is the store's.
func (d *database) Forget(ctx context.Context, copy string) error {
	s, err := d.open(ctx)
	if err != nil {
		return err
	}
	return s.Forget(ctx, copy)
}

// FindLines is the store's.
func (d *database) FindLines(ctx context.Context, copy string,
	refs []int64) ([]stream.Line, error) {
	return with(ctx, d, func(s *store.Store) ([]stream.Line, error) {
		return s.FindLines(ctx, copy, refs)
	})
}

// AddLines is the store's.
func (d *database) AddLines(ctx context.Context, copy string,
	lines []stream.Line) error {
	s, err := d.open(ctx)
	if err != nil {
		return err
	}
	return s.AddLines(ctx, copy, lines)
}

// Lapse is the store's.
func (d *database) Lapse(ctx context.Context, before time.Time) error {
	s, err := d.open(ctx)
	if err != nil {
		return err
	}
	return s.Lapse(ctx, before)
}

// Held is the store's.
func (d *database) Held(ctx context.Context, session string,
	keys []string) (int64, error) {
	return with(ctx, d, func(s *store.Store) (int64, error) {
		return s.Held(ctx, session, keys)
	})
}

// Marked is the store's.
func (d *database) Marked(ctx context.Context,
	prefix string) (map[string]string, error) {
	return with(ctx, d, func(s *store.Store) (map[string]string, error) {
		return s.Marked(ctx, prefix)
	})
}
