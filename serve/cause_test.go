// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve

import (
	"errors"
	"testing"
	"time"
)

// TestTheFirstCauseIsSaid takes away one thing that holds karl back at a
// time, and wants the next to be the cause.
//
//	tests: state.currency
//	behaviour: names the cause that matters most, and none when up to date
//	ft:id=karl.serve.status.cause
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestTheFirstCauseIsSaid(t *testing.T) {
	t.Parallel()
	bad := errors.New("made up")
	st := state{waiting: 2, trouble: map[string]error{
		"database": bad, "disk": bad, "index": bad}}
	steps := []struct {
		want Cause
		mend func()
	}{
		{Database, func() { delete(st.trouble, "database") }},
		{Disk, func() { delete(st.trouble, "disk") }},
		{Loading, func() { st.current = time.Unix(1, 0) }},
		{Index, func() { delete(st.trouble, "index") }},
		{Waiting, func() { st.waiting = 0 }},
		{Failing, func() {}},
	}
	for _, step := range steps {
		got := st.currency(1)
		if got.Cause != step.want || !got.Behind || got.Why == "" {
			t.Fatalf("got %+v, want %s", got, step.want)
		}
		step.mend()
	}
	if got := st.currency(0); got.Behind || got.Cause != "" || got.Why != "" {
		t.Errorf("up to date it said %+v", got)
	}
}
