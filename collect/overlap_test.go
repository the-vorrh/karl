// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"context"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/archive"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// read reads made up directories, all of which must be sound.
func read(t *testing.T, dirs ...archive.Dir) (got []stream.Source) {
	t.Helper()
	for s, err := range archive.ReadAll(dirs...) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	return got
}

// ordered is the words of a session by position.
func ordered(t *testing.T, s *store.Store, key string) []string {
	t.Helper()
	return turns(t, s, stream.Who{Session: key})
}

// generation is the store's now.
func generation(t *testing.T, s *store.Store) int64 {
	t.Helper()
	n, err := s.Generation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestOverlap imports two copies of a conversation, neither holding all of
// it, with either one stored first. Both orders must end alike, lose
// nothing, and then stay still.
//
//	tests: archive.ReadAll, Run
//	behaviour: ends alike whichever copy of a conversation is first
//	ft:id=karl.collect.overlap.overlap
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestOneWholeCopy
//	added: 2026-12-22
func TestOverlap(t *testing.T) {
	t.Parallel()
	const one, two = "2020-01-01T00:00:00", "2020-02-01T00:00:00"
	const three, four = "2020-03-01T00:00:00", "2020-04-01T00:00:00"
	a := archive.Dir{Path: dated(t, "a", one, two, four), Name: "first"}
	b := archive.Dir{Path: dated(t, "a", two, three), Name: "second"}
	want := []string{"said " + one, "said " + two, "said " + three,
		"said " + four}
	for _, early := range []archive.Dir{a, b} {
		s := database(t)
		ran(t, s, [4]int{1, 0, 1, 0}, read(t, early)...)
		ran(t, s, [4]int{1, 0, 1, 0}, read(t, a, b)...)
		if got := ordered(t, s, "chatgpt:a"); !slices.Equal(got, want) {
			t.Fatalf("got %q", got)
		}
		if got := streamed(t, s, "second"); !slices.Equal(got, want) {
			t.Fatalf("the name that holds has %q", got)
		}
		before := generation(t, s)
		idle := ran(t, s, [4]int{1, 1, 0, 0}, read(t, a, b)...)
		if generation(t, s) != before || idle.Replaced != 0 {
			t.Fatalf("an idle run changed something: %+v", idle)
		}
	}
}
