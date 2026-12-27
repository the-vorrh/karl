// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/stream"
)

// TestFollowGetsPastDamage passes over what cannot be read, counts it, and
// keeps the count with the index.
//
//	tests: Follow, Find
//	behaviour: passes over damage, counts it and keeps the count
//	ft:id=karl.recall.damage.follow_gets_past_damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestFollowGetsPastDamage(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("eft one")
	p.in("two", "eft two", "eft three")
	p.put("eft four")
	p.spoil("two")
	path := filepath.Join(t.TempDir(), "index")
	r := opened(t, p.store, path)
	follow(t, r)
	for range 2 {
		a := find(t, r, "eft", 9)
		if !slices.Equal(texts(a), []string{"eft four", "eft one"}) ||
			a.Damaged != 2 {
			t.Fatalf("got %+v", a)
		}
		follow(t, r)
		r = opened(t, p.store, path)
	}
	if last := r.current().last; last != 4 {
		t.Errorf("read to %d", last)
	}
}

// TestFollowGetsPastABatchOfDamage moves on when a whole read is damaged.
//
//	tests: Follow
//	behaviour: moves on when whole reads are damaged
//	ft:id=karl.recall.damage.follow_gets_past_a_batch_of_damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestAFailingStoreIsAnError
//	added: 2026-12-22
func TestFollowGetsPastABatchOfDamage(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	words := make([]string, 2*batchSize)
	for i := range words {
		words[i] = "ewe"
	}
	p.in("two", words...)
	p.put("ewe", "ewe", "ewe", "ewe", "ewe")
	p.spoil("two")
	a := find(t, fresh(t, p), "ewe", 1)
	if a.Total != 5 || a.Damaged != 2*batchSize {
		t.Fatal(a.Total, a.Damaged)
	}
}

// TestDamagedUnderFind stands another in for what is damaged after it was
// indexed, and says so.
//
//	tests: Find
//	behaviour: stands a sound repeat in for a damaged event
//	ft:id=karl.recall.damage.damaged_under_find
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestFindFails
//	added: 2026-12-22
func TestDamagedUnderFind(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	// The damaged copy is the newer, so it is read first.
	p.put("jay twice")
	p.in("two", "jay twice")
	p.in("two", "jay lone")
	r := fresh(t, p)
	p.spoil("two")
	a := find(t, r, "jay", 9)
	if !slices.Equal(texts(a), []string{"jay twice"}) || a.Damaged != 2 ||
		a.Total != 1 || a.Found[0].ID != 1 || a.Found[0].Also != nil {
		t.Fatalf("got %+v", a)
	}
}

// TestLatestPastDamage answers an empty query with what can be read.
//
//	tests: Find
//	behaviour: answers an empty query with what can be read
//	ft:id=karl.recall.damage.latest_past_damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestFindFails
//	added: 2026-12-22
func TestLatestPastDamage(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("kit one")
	p.in("two", "kit two")
	r := fresh(t, p)
	p.spoil("two")
	a := find(t, r, "", 5)
	if !slices.Equal(texts(a), []string{"kit one"}) || a.Damaged != 1 ||
		a.Total != 2 {
		t.Fatalf("got %+v", a)
	}
}

// TestAFailingStoreIsAnError does not take a failure for damage.
//
//	tests: Follow
//	behaviour: returns a store failure as an error, not damage
//	anti-test of: TestFollowGetsPastDamage
//	ft:id=karl.recall.damage.a_failing_store_is_an_error
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-22
func TestAFailingStoreIsAnError(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("lark")
	h := hooks{after: func(int64, []stream.Kind) error { return errDown }}
	r := opened(t, h.over(t, p.store),
		filepath.Join(t.TempDir(), "index"))
	if err := r.Follow(context.Background()); !errors.Is(err, errDown) {
		t.Fatal(err)
	}
}
