// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// dated puts a made up conversation into a directory of its own, with one
// message for each stamp, and returns the directory.
func dated(t *testing.T, id string, stamps ...string) string {
	t.Helper()
	text := "<!-- window 1 (" + stamps[0] + "Z -- " +
		stamps[len(stamps)-1] + "Z): ChatGPT conversation " + id +
		", the branch ChatGPT showed. -->\n\n# A made-up title\n\n"
	for _, at := range stamps {
		text += "### " + at + "  OPERATOR\n\nsaid " + at + "\n\n"
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "01-window.md")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// streamed is the words of everything one name said or heard, in order.
func streamed(t *testing.T, s *store.Store, name string) []string {
	t.Helper()
	return turns(t, s, stream.Who{Name: name})
}

// turns is the words of one party's turns, as a span orders them.
func turns(t *testing.T, s *store.Store, who stream.Who) (said []string) {
	t.Helper()
	span := stream.Span{Who: []stream.Who{who}}
	got, err := s.Span(context.Background(), span, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		if e.Event.HasTurn() {
			said = append(said, words(e.Event))
		}
	}
	return said
}

// TestLateHistory imports a conversation older than some of what is held
// and newer than the rest. It must fall into its place in the stream,
// though a follower meets it last.
//
//	tests: Run, store.Span, store.After
//	behaviour: puts late history in its place in time
//	ft:id=karl.collect.late.late_history
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=TestByNameLeavesOthers
//	added: 2026-12-22
func TestLateHistory(t *testing.T) {
	t.Parallel()
	const early, late, last = "2020-01-01T00:00:00",
		"2020-05-01T00:00:00", "2020-09-01T00:00:00"
	s := database(t)
	for _, dir := range []string{dated(t, "a", early), dated(t, "b", last),
		dated(t, "c", late)} {
		ran(t, s, [4]int{1, 0, 1, 0}, sources(t, dir, "made-up")...)
	}
	want := []string{"said " + early, "said " + late, "said " + last}
	if got := streamed(t, s, "made-up"); !slices.Equal(got, want) {
		t.Fatalf("the stream is %q", got)
	}
	typed := stream.Turn(vulturev1.TurnKind_TURN_KIND_TYPED)
	got, err := s.After(context.Background(), 0, 100, typed)
	if err != nil || len(got) != 3 || words(got[2].Event) != want[1] {
		t.Fatalf("a follower got %d, error %v", len(got), err)
	}
}
