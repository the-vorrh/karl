package serve

import (
	"context"
	"iter"
	"sync"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture/cite"
)

// database is a store opened when first wanted, so that karl can start
// before its database does.
type database struct {
	url string
	mu  sync.Mutex
	s   *store.Store
}

// open gives the store, opening it if that has not worked yet.
func (d *database) open(ctx context.Context) (*store.Store, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.s != nil {
		return d.s, nil
	}
	s, err := store.Open(ctx, d.url)
	if err != nil {
		return nil, err
	}
	d.s = s
	return s, nil
}

// release closes the store's connections, if it is open.
func (d *database) release() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.s != nil {
		d.s.Release()
	}
}

// close lets go of the store.
func (d *database) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.s != nil {
		d.s.Close()
		d.s = nil
	}
}

// with runs one call on the store.
func with[T any](
	ctx context.Context, d *database,
	call func(*store.Store) (T, error),
) (T, error) {
	s, err := d.open(ctx)
	if err != nil {
		var none T
		return none, err
	}
	return call(s)
}

// sizes is how much the store holds.
func (d *database) sizes(ctx context.Context) (map[string]int64, error) {
	return with(ctx, d, func(s *store.Store) (map[string]int64, error) {
		return s.Sizes(ctx)
	})
}

// ping asks the database for the least thing it can give.
func (d *database) ping(ctx context.Context) error {
	_, err := d.Generation(ctx)
	return err
}

// Put is the store's.
func (d *database) Put(
	ctx context.Context, session stream.Session, items []stream.Item,
) (int, error) {
	return with(ctx, d, func(s *store.Store) (int, error) {
		return s.Put(ctx, session, items)
	})
}

// ReplaceFrom is the store's.
func (d *database) ReplaceFrom(
	ctx context.Context, session stream.Session,
	items iter.Seq2[stream.Item, error],
) (int, error) {
	s, err := d.open(ctx)
	if err != nil {
		return 0, err
	}
	return s.ReplaceFrom(ctx, session, items)
}

// Mark is the store's.
func (d *database) Mark(ctx context.Context, source string) (string, error) {
	return with(ctx, d, func(s *store.Store) (string, error) {
		return s.Mark(ctx, source)
	})
}

// SetMark is the store's.
func (d *database) SetMark(ctx context.Context, source, mark string) error {
	s, err := d.open(ctx)
	if err != nil {
		return err
	}
	return s.SetMark(ctx, source, mark)
}

// MoveMark is the store's.
func (d *database) MoveMark(
	ctx context.Context, source, from, to string,
) (bool, error) {
	return with(ctx, d, func(s *store.Store) (bool, error) {
		return s.MoveMark(ctx, source, from, to)
	})
}

// Generation is the store's.
func (d *database) Generation(ctx context.Context) (int64, error) {
	return with(ctx, d, func(s *store.Store) (int64, error) {
		return s.Generation(ctx)
	})
}

// After is the store's.
func (d *database) After(
	ctx context.Context, id int64, limit int, kinds ...stream.Kind,
) ([]store.Stored, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Stored, error) {
		return s.After(ctx, id, limit, kinds...)
	})
}

// Get is the store's.
func (d *database) Get(
	ctx context.Context, ids []int64,
) ([]store.Stored, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Stored, error) {
		return s.Get(ctx, ids)
	})
}

// Among is the store's.
func (d *database) Among(
	ctx context.Context, ids []int64, span stream.Span,
) ([]int64, store.Tally, error) {
	s, err := d.open(ctx)
	if err != nil {
		return nil, store.Tally{}, err
	}
	return s.Among(ctx, ids, span)
}

// Latest is the store's.
func (d *database) Latest(
	ctx context.Context, span stream.Span, limit int,
) ([]store.Stored, store.Tally, error) {
	s, err := d.open(ctx)
	if err != nil {
		return nil, store.Tally{}, err
	}
	return s.Latest(ctx, span, limit)
}

// Refs is the store's.
func (d *database) Refs(
	ctx context.Context, prefix string, limit int,
) ([]store.Stored, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Stored, error) {
		return s.Refs(ctx, prefix, limit)
	})
}

// Around is the store's.
func (d *database) Around(
	ctx context.Context, id int64, events int,
) ([]store.Stored, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Stored, error) {
		return s.Around(ctx, id, events)
	})
}

// Cited is the store's.
func (d *database) Cited(
	ctx context.Context, ref *cite.Ref,
) ([]store.Stored, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Stored, error) {
		return s.Cited(ctx, ref)
	})
}

// Span is the store's.
func (d *database) Span(
	ctx context.Context, span stream.Span, limit int,
) ([]store.Stored, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Stored, error) {
		return s.Span(ctx, span, limit)
	})
}

// Nearest is the store's.
func (d *database) Nearest(
	ctx context.Context, at time.Time, span stream.Span,
) (before, after *store.Stored, err error) {
	s, err := d.open(ctx)
	if err != nil {
		return nil, nil, err
	}
	return s.Nearest(ctx, at, span)
}

// Identify is the store's.
func (d *database) Identify(
	ctx context.Context, asked string,
) ([]store.Identity, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Identity, error) {
		return s.Identify(ctx, asked)
	})
}

// Names is the store's.
func (d *database) Names(ctx context.Context) ([]store.Named, error) {
	return with(ctx, d, func(s *store.Store) ([]store.Named, error) {
		return s.Names(ctx)
	})
}
