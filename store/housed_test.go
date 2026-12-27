// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"errors"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// under is a session kept under a project.
func under(s stream.Session, project string) stream.Session {
	s.About.SetProject(project)
	return s
}

// TestHousedGivesAProjectsSessions stores two sessions of a project, a
// subagent of one, and a session of another project.
//
//	tests: Store.Housed
//	behaviour: gives a project's own sessions, the last heard from first
//	ft:id=karl.store.housed.a_projects_sessions
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-24
func TestHousedGivesAProjectsSessions(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 1, under(sess("old"), "-made-ada"), item("old:1", 1))
	put(t, s, 1, under(sess("new"), "-made-ada"), item("new:2", 2))
	put(t, s, 1, under(sess("else"), "-made-bo"), item("else:3", 3))
	put(t, s, 1, under(sub("sub", "id-new"), "-made-ada"), item("sub:4", 4))
	got, err := s.Housed(t.Context(), "-made-ada")
	if err != nil || len(got) != 2 || got[0].Key != "new" ||
		got[1].Key != "old" {
		t.Fatalf("%+v %v", got, err)
	}
	both, err := s.Housed(t.Context(), "-made-ada", "-made-bo")
	if err != nil || len(both) != 3 || both[0].Key != "else" {
		t.Errorf("two projects: %+v %v", both, err)
	}
	if h := got[0]; h.Native != "id-new" || h.Platform != "claude" ||
		!h.First.Equal(minute(2)) || !h.Last.Equal(minute(2)) {
		t.Errorf("%+v", h)
	}
}

// TestHousedRefusesWhatItCannotRead spoils what is packed about a session,
// and then closes the store.
//
//	tests: Store.Housed
//	behaviour: says a damaged session is damaged, and that a query failed
//	anti-test of: TestHousedGivesAProjectsSessions
//	ft:id=karl.store.housed.damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-24
func TestHousedRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	s := open(t, pgtest.Fresh(t))
	put(t, s, 1, under(sess("a"), "-made-ada"), item("a:1", 1))
	_, err := s.pool.Exec(t.Context(),
		"UPDATE sessions SET about = '\\xff'")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Housed(t.Context(), "-made-ada")
	if !errors.Is(err, ErrDamaged) || got != nil {
		t.Errorf("%v %v", got, err)
	}
	s.Close()
	if _, err := s.Housed(t.Context(), "-made-ada"); err == nil {
		t.Error("a closed store answered")
	}
}
