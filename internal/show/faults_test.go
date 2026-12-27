// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package show

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/serve"
)

// TestWhatIsLeftOutIsSaidAndNoMore lists as many as are shown, and one
// more.
//
//	tests: failures, stages, listed, bytes
//	behaviour: says how many were left out when some were, says nothing of
//	it otherwise, and writes no empty list
//	ft:id=karl.internal.show.left_out
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestStateSaysIt
//	added: 2026-12-23
func TestWhatIsLeftOutIsSaidAndNoMore(t *testing.T) {
	t.Parallel()
	for extra, want := range []string{"", "and 1 more\n"} {
		var b strings.Builder
		failures(&b, make([]serve.Failure, mostFailures+extra))
		got := b.String()
		if strings.Contains(got, " more") != (want != "") ||
			!strings.HasSuffix(got, want) {
			t.Errorf("%d more: %q", extra, got)
		}
	}
	full := stages(make([]measure.Part, mostStages))
	over := stages(make([]measure.Part, mostStages+1))
	if len(full) != mostStages || over[len(over)-1] != "and 1 shorter" {
		t.Error(full, over)
	}
	var b strings.Builder
	listed(&b, "stages", nil)
	if b.Len() != 0 || bytes(0) != "0 B" {
		t.Errorf("wrote %q of nothing, and %s", b.String(), bytes(0))
	}
}

// TestLinesStayWithinTheirWidth wraps words that fall one past the edge.
//
//	tests: wrap
//	behaviour: no line takes more columns than the width
//	ft:id=karl.internal.show.width
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestSlowTellsTheStory
//	added: 2026-12-23
func TestLinesStayWithinTheirWidth(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	wrap(&b, "", "  ", strings.Repeat("a", width)+"b "+
		strings.Repeat("c", width))
	for line := range strings.Lines(b.String()) {
		if n := utf8.RuneCountInString(strings.TrimRight(line, "\n")); n >
			width {
			t.Errorf("%d columns: %q", n, line)
		}
	}
}

// TestStatsAreInOrderAndInTheirColumns writes operations out of order, one
// with a name as wide as its column and one that failed once.
//
//	tests: byName, operation, sizes
//	behaviour: orders by name and then tags, keeps a name apart from the
//	numbers, counts a single failure, and writes sizes there were only then
//	ft:id=karl.internal.show.columns
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	anti-test of: TestStatsBesideLastWeek
//	added: 2026-12-23
func TestStatsAreInOrderAndInTheirColumns(t *testing.T) {
	t.Parallel()
	keys := [][2]string{{"b", "a"}, {"a", "b"}, {"a", "a"}}
	slices.SortFunc(keys, byName)
	if !slices.Equal(keys, [][2]string{{"a", "a"}, {"a", "b"}, {"b", "a"}}) {
		t.Error("in the order", keys)
	}
	var b strings.Builder
	wide := strings.Repeat("n", named)
	operation(&b, [2]string{wide, ""},
		weeks{this: measure.Stat{Calls: 1}})
	got := b.String()
	if !strings.HasPrefix(got, wide+"\n") || strings.Count(got, "\n") != 2 {
		t.Errorf("wrote %q", got)
	}
	b.Reset()
	operation(&b, [2]string{"op", ""}, weeks{this: measure.Stat{
		Counts: map[string]int64{"failed": 1}}})
	if got := b.String(); !strings.Contains(got, "failed 1") {
		t.Errorf("wrote %q", got)
	}
	b.Reset()
	sizes(&b, nil, map[string]int64{"events": 3})
	if !strings.Contains(b.String(), "events") {
		t.Errorf("wrote %q", b.String())
	}
}
