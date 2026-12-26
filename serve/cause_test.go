// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve

import (
	"errors"
	"fmt"
	"strings"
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

// refused is a database that answered, and would not have karl.
type refused string

// Error is how it said so.
func (r refused) Error() string { return "refused with " + string(r) }

// SQLState is the code it gave, as Postgres's errors have one.
func (r refused) SQLState() string { return string(r) }

// TestADatabaseThatIsUpIsNotSaidToBeDown gives karl a database that is there
// and will not have it, and one that is not there.
//
//	tests: advised, state.currency
//	behaviour: says to start Postgres only when it did not answer, and otherwise what is wrong in it
//	ft:id=karl.serve.status.setup
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-25
func TestADatabaseThatIsUpIsNotSaidToBeDown(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New("no such file"), "start Postgres"},
		{refused("57P03"), "start Postgres"},
		{fmt.Errorf("schema: %w", refused("3D000")), "createdb"},
		{refused("28000"), "does not let this user in"},
		{refused("28P01"), "password"},
	} {
		st := state{trouble: map[string]error{"database": c.err}}
		why, all := st.currency(0).Why, st.troubles()
		if !strings.Contains(why, c.want) ||
			!strings.HasPrefix(all[0], why) {
			t.Errorf("%v: said %q and %q", c.err, why, all)
		}
	}
}
