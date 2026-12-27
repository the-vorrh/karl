// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"slices"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// listed checks what Names gives.
func listed(t *testing.T, s *Store, want ...Named) {
	t.Helper()
	got, err := s.Names(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("names are %v, want %v", got, want)
	}
}

// roster is sessions that share names, differ in case, renamed themselves,
// and have times, no times or no events but their names.
func roster(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t))
	untimed := item("u", 1)
	untimed.Time = time.Time{}
	put(t, s, 4, sess("a"), append(lines("x", 3), named("na", 9, "ada"))...)
	put(t, s, 3, sess("b"), item("y", 7), untimed, named("nb", 9, "ada"))
	put(t, s, 2, sub("c", "id-a"), item("z", 9), named("nc", 99, "ada"))
	put(t, s, 1, sess("d"), item("x:2", 2), named("nd", 9, "Ada"))
	put(t, s, 1, sess("e"), untimed, named("ne", 9, "bo"))
	put(t, s, 2, sess("f"), named("nf", 1, "ada"), named("nf2", 2, "cy"))
	put(t, s, 2, sess("g"), item("w", 20),
		naming("ng", 9, vulturev1.NameKind_NAME_KIND_CUSTOM_TITLE, "ada"))
	return s
}

// TestNames lists each present name once, with its sessions and times.
//
//	tests: Store.Names
//	behaviour: lists each present name once with its sessions and times
//	ft:id=karl.store.names.names
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestNames(t *testing.T) {
	t.Parallel()
	s := roster(t)
	listed(t, s,
		Named{Name: "Ada", Sessions: 1, First: minute(2), Last: minute(2)},
		Named{Name: "ada", Sessions: 2, Subagents: 1,
			First: minute(1), Last: minute(9)},
		Named{Name: "bo", Sessions: 1},
		Named{Name: "cy", Sessions: 1})
}

// TestNamesFollowReplace narrows the times when events are taken away, and
// drops a name that no session has any longer.
//
//	tests: Store.Names, Store.Replace
//	behaviour: narrows times and drops names after a replace
//	anti-test of: TestNames
//	ft:id=karl.store.names.names_follow_replace
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestNamesFollowReplace(t *testing.T) {
	t.Parallel()
	s := roster(t)
	replace(t, s, sess("a"), item("x:3", 3), named("na", 9, "ada"))
	replace(t, s, sub("c", "id-a"), item("z", 9))
	replace(t, s, sess("d"))
	listed(t, s,
		Named{Name: "ada", Sessions: 2, First: minute(3), Last: minute(7)},
		Named{Name: "bo", Sessions: 1},
		Named{Name: "cy", Sessions: 1})
}
