// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import "testing"

// TestABatchHalfDamagedIsNotTheEnd reads two events at a time, where the
// first two are one sound and one not.
//
//	tests: Recall.batch, Recall.catchUp
//	behaviour: a follow reads past damage to the end of the store
//	anti-test of: TestFollowGetsPastDamage
//	ft:id=karl.recall.behind.batch
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestABatchHalfDamagedIsNotTheEnd(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("eft one")
	p.in("bad", "eft two")
	p.put("eft three")
	p.spoil("bad")
	r := opened(t, p.store, indexPath(t))
	r.reads = 2
	follow(t, r)
	wants(t, r, "eft", "eft one", "eft three")
}

// TestDamageRemovedIsNoLongerCounted takes away what could not be read
// after it was passed over and before the follow asks who holds it.
//
//	tests: Recall.spoilt, Recall.reap
//	behaviour: a damaged event the store removes is not counted any more
//	anti-test of: TestFollowGetsPastDamage
//	ft:id=karl.recall.behind.removed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestDamageRemovedIsNoLongerCounted(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("eft one")
	p.in("bad", "eft two")
	p.spoil("bad")
	// Read after it, so that what the index reads on from stays.
	p.put("eft three")
	gone := false
	r := opened(t, hooks{holdings: func() error {
		if !gone {
			gone = true
			p.replace("bad", nil)
		}
		return nil
	}}.over(t, p.store), indexPath(t))
	follow(t, r)
	follow(t, r)
	if a := find(t, r, "eft", 9); a.Damaged != 0 || a.Total != 2 {
		t.Error("damaged", a.Damaged, "of", a.Total)
	}
}
