// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
)

// TestMoveMark moves a mark only from where it was read.
//
//	tests: Store.MoveMark
//	behaviour: a mark moved since it was read is left, and none is a place too
//	ft:id=karl.store.move_mark
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-26
func TestMoveMark(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	for _, c := range []struct {
		from, to string
		moved    bool
		now      string
	}{
		{"1", "2", false, ""}, {"", "1", true, "1"},
		{"", "9", false, "1"}, {"1", "2", true, "2"},
		{"1", "3", false, "2"},
	} {
		moved, err := s.MoveMark(t.Context(), "a", c.from, c.to)
		if err != nil || moved != c.moved {
			t.Errorf("from %q to %q: %v, %v", c.from, c.to, moved, err)
		}
		mark(t, s, "a", c.now)
	}
	mark(t, s, "b", "")
}

// TestAntiMoveMark has many move one mark at once.
//
//	tests: Store.MoveMark
//	behaviour: of those that read one mark, one moves it
//	anti-test of: TestMoveMark
//	ft:id=karl.store.move_mark.at_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe;postgres
//	ft:objective=none
//	added: 2026-12-26
func TestAntiMoveMark(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	for _, from := range []string{"", "0"} {
		if from != "" {
			if err := s.SetMark(t.Context(), "a", from); err != nil {
				t.Fatal(err)
			}
		}
		var moved atomic.Int64
		var all sync.WaitGroup
		for i := range 8 {
			all.Go(func() {
				did, err := s.MoveMark(t.Context(), "a", from,
					strconv.Itoa(i+1))
				if err != nil {
					t.Error(err)
				}
				if did {
					moved.Add(1)
				}
			})
		}
		all.Wait()
		if moved.Load() != 1 {
			t.Errorf("from %q, %d moved it", from, moved.Load())
		}
	}
}
