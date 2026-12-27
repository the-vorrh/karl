// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/stream"
)

// idOf is a made up id, its first eight characters all one letter.
func idOf(letter string, n int) string {
	return fmt.Sprintf("%s-made-%d", strings.Repeat(letter, idStart), n)
}

// identified are sessions whose ids could be taken for each other's: two
// that start alike, one whose id starts with another's whole, one of
// another harness, two with one id, and one with a short id.
func identified(t *testing.T) *Store {
	s := open(t, pgtest.Fresh(t))
	other := withID("codex:x", idOf("d", 1))
	other.Platform = "codex"
	for _, each := range []stream.Session{
		withID("claude:a", idOf("a", 1)), withID("claude:b", idOf("e", 1)),
		withID("claude:near", idOf("a", 1)+"0"), other,
		withID("claude:c", idOf("e", 2)),
		withID("claude:twin1", idOf("f", 1)),
		withID("claude:twin2", idOf("f", 1)),
		withID("claude:short", "abc"),
	} {
		put(t, s, 1, each, item(each.Key, 1))
	}
	return s
}

// meant are the keys an id means.
func meant(t *testing.T, s *Store, asked string) []string {
	t.Helper()
	got, err := s.Identify(context.Background(), asked)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, i := range got {
		keys = append(keys, i.Key)
	}
	return keys
}

// TestIdentifyFindsASessionByItsID asks by a key, an id, an id under its
// platform and the start of one, and by ids that several have.
//
//	tests: Store.Identify, whole, Apart
//	behaviour: finds a session by key, id, platform and id, or an id's start
//	ft:id=karl.store.identify.a_session_by_its_id
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestIdentifyFindsASessionByItsID(t *testing.T) {
	t.Parallel()
	s := identified(t)
	twins := []string{"claude:twin1", "claude:twin2"}
	for asked, want := range map[string][]string{
		"claude:a":               {"claude:a"},
		idOf("a", 1):             {"claude:a"},
		"claude:" + idOf("e", 1): {"claude:b"},
		idOf("a", 1) + "0":       {"claude:near"},
		idOf("a", 1)[:idStart]:   {"claude:a", "claude:near"},
		"codex:dddddddd":         {"codex:x"},
		"claude:eeeeeeee":        {"claude:b", "claude:c"},
		"abc":                    {"claude:short"},
		idOf("f", 1):             twins,
		"ffffffff":               twins,
	} {
		if got := meant(t, s, asked); !slices.Equal(got, want) {
			t.Errorf("%q means %q, not %q", asked, got, want)
		}
	}
	got, _ := s.Identify(context.Background(), idOf("f", 1))
	if names := Apart(got); !slices.Equal(names, twins) {
		t.Errorf("two of one id are told apart as %q", names)
	}
}

// TestIdentifyFindsNoneThatWereNotAsked asks by too little of an id, by
// another harness's, and by what no session has.
//
//	tests: Store.Identify
//	behaviour: gives no session for too little of an id or for another's
//	anti-test of: TestIdentifyFindsASessionByItsID
//	ft:id=karl.store.identify.none_not_asked_for
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestIdentifyFindsNoneThatWereNotAsked(t *testing.T) {
	t.Parallel()
	s := identified(t)
	for _, asked := range []string{"", "ab", "aaaaaaa", "claude:",
		"codex:" + idOf("a", 1), "codex:aaaaaaaa", "claude:abcd",
		"nobody-at-all"} {
		if got := meant(t, s, asked); got != nil {
			t.Errorf("%q means %q", asked, got)
		}
	}
	s.Close()
	if _, err := s.Identify(context.Background(), "claude:a"); err == nil {
		t.Error("a closed store identified a session")
	}
}
