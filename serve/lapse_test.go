// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/sessions"
)

// TestAPassEndsByDroppingWhatFinishedFilesKept asks, at the end of each
// pass, to drop what was last written longer ago than is read on.
//
//	tests: Server
//	behaviour: drops read-on state of files not written to lately
//	ft:id=karl.serve.lapse.a_pass_ends_by_dropping
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAPassEndsByDroppingWhatFinishedFilesKept(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start()
	r.rest()
	first := r.now.Add(-sessions.ReadOnWithin)
	r.now = r.now.Add(time.Hour)
	r.pass()
	want := []time.Time{first, first.Add(time.Hour)}
	if !slices.Equal(r.lapsed, want) {
		t.Errorf("asked to drop before %v, want %v", r.lapsed, want)
	}
}

// TestADropThatFailsIsTriedAgain pauses as for any failing database, and
// asks again at the next pass.
//
//	tests: Server
//	behaviour: tries a failed drop again
//	anti-test of: TestAPassEndsByDroppingWhatFinishedFilesKept
//	ft:id=karl.serve.lapse.a_drop_that_fails_is_tried_again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestADropThatFailsIsTriedAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.lapsing = errMade
	r.start()
	paused := r.rest()
	r.pass()
	if len(r.lapsed) != 2 || paused <= 0 {
		t.Errorf("asked %d times, pausing %v", len(r.lapsed), paused)
	}
}
