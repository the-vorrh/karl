// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"slices"
	"testing"

	"github.com/the-vorrh/karl/stream"
)

// TestHelpersCounted counts the matches that only subagents hold, which a
// span without them leaves out.
//
//	tests: Recall.helpers, state.count
//	behaviour: says how many matches taking in subagents would add
//	ft:id=karl.recall.hints.helpers
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestHelpersCounted(t *testing.T) {
	t.Parallel()
	k := real(t)
	k.put(t, session("a", ""), line("a1", 100, turn("otter one")),
		named("ada"))
	k.put(t, session("s", "a"), line("s1", 200, turn("otter two")),
		line("s2", 300, turn("otter three")))
	k.put(t, session("b", ""), line("b1", 400, turn("otter four")))
	ada := []stream.Who{{Name: "ada"}}
	for want, span := range map[[2]int]stream.Span{
		{2, 2}: {},
		{4, 0}: {Subs: true},
		{1, 2}: {Who: ada},
		{3, 0}: {Who: ada, Subs: true},
	} {
		a := asked(t, k.recall, "otter", span, 9)
		if got := [2]int{a.Total, a.Helpers}; got != want {
			t.Errorf("%+v: %v, want %v", span, got, want)
		}
	}
}

// TestCalled lists the names sessions have now, each once.
//
//	tests: Recall.Called
//	behaviour: the names of the sessions as of the last follow
//	ft:id=karl.recall.hints.called
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestCalled(t *testing.T) {
	t.Parallel()
	k := real(t)
	k.put(t, session("a", ""), line("a1", 1, turn("otter")), named("bo"))
	k.put(t, session("b", ""), line("b1", 2, turn("otter")), named("ada"))
	k.put(t, session("c", ""), line("c1", 3, turn("otter")), named("bo"))
	k.put(t, session("d", ""), line("d1", 4, turn("otter")))
	if got := k.recall.Called(); !slices.Equal(got,
		[]string{"ada", "bo"}) {
		t.Errorf("%q", got)
	}
}
