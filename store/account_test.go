// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// TestWhatASessionHoldsIsItsOwn counts for one session the events it
// shares with another, and none that only the other has, both when asked
// and in the put of a source's last items.
//
//	tests: Held, PutReached
//	behaviour: counts as held only what the session itself holds
//	ft:id=karl.store.account.what_a_session_holds_is_its_own
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestAnEventLostOrDoubledOnTheWayIsAFault
//	added: 2026-12-23
func TestWhatASessionHoldsIsItsOwn(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	x := item("x", 1)
	put(t, s, 2, sess("one"), x, item("y", 2))
	put(t, s, 1, sess("other"), x, item("z", 2))
	ctx := context.Background()
	for key, want := range map[string]int64{"one": 2, "other": 2, "no": 0} {
		got, err := s.Held(ctx, key, []string{"x", "y", "made-up"})
		if key == "other" {
			got, err = s.Held(ctx, key, []string{"x", "z", "y"})
		}
		if err != nil || got != want {
			t.Errorf("%s holds %d, %v", key, got, err)
		}
	}
	var held int64
	reach := stream.Reach{Close: func(_, n int64) map[string]string {
		held = n
		return nil
	}}
	_, err := s.PutReached(ctx, sess("one"), []stream.Item{x}, reach)
	if err != nil || held != 1 {
		t.Errorf("held %d of one item, %v", held, err)
	}
}
