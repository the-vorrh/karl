// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package show_test

import (
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/the-vorrh/karl/internal/show"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/serve"
)

// base is a made up time.
var base = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// check wants each part in the text, and no line over 78 columns.
func check(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("lacks %q in:\n%s", part, got)
		}
	}
	for _, line := range strings.Split(got, "\n") {
		if utf8.RuneCountInString(line) > 78 {
			t.Errorf("a line of %d: %q", utf8.RuneCountInString(line), line)
		}
	}
}

// TestStateSaysIt writes a karl that is behind, with troubles and failures.
//
//	tests: State
//	behaviour: says what karl is doing, how far behind and what failed
//	ft:id=karl.internal.show.state
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestStateSaysIt(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a-very-long-made-up-directory/", 4) + "x.jsonl"
	s := serve.Status{Doing: "collecting", Read: 3,
		Trouble:    []string{strings.Repeat("the disk is nearly full ", 6)},
		IndexBytes: 2_000_000, FreeBytes: 3e9, MinFree: 5e9,
		Currency: serve.Currency{Behind: true, Why: "2 sources wait",
			Current: base}}
	for range 12 {
		s.Failures = append(s.Failures,
			serve.Failure{Origin: long, Reason: "made up"})
	}
	var b strings.Builder
	if err := show.State(&b, s, time.UTC); err != nil {
		t.Fatal(err)
	}
	check(t, b.String(), "doing: collecting\n", "up to date at: 02-03 04:05",
		"behind: 2 sources wait\n", "search index: 2.0 MB\n",
		"free disk: 3.0 GB (collects above 5.0 GB)", "trouble: the disk",
		"failed: 12 sources\n", "and 2 more\n")
}

// TestStateWithNothingWrong writes a karl that has nothing to say against
// it and has not been through everything.
//
//	tests: State
//	behaviour: says nothing of trouble or failure when there is none
//	anti-test of: TestStateSaysIt
//	ft:id=karl.internal.show.state_quiet
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestStateWithNothingWrong(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	if err := show.State(&b, serve.Status{}, time.UTC); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	check(t, got, "up to date at: not yet\n")
	for _, part := range []string{"behind", "trouble", "failed"} {
		if strings.Contains(got, part) {
			t.Errorf("spoke of %s:\n%s", part, got)
		}
	}
}

// TestSlowTellsTheStory writes one slow answer, and then none.
//
//	tests: Slow
//	behaviour: gives each slow one its stages, counts and request
//	ft:id=karl.internal.show.slow
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSlowTellsTheStory(t *testing.T) {
	t.Parallel()
	story := measure.Story{Name: "serve.answer", At: base, Failed: true,
		Took: 1240 * time.Millisecond,
		Tags: map[string]string{"move": "find", "harness": "made-up"},
		Stages: []measure.Part{
			{Name: "wait", Took: 12 * time.Microsecond, Times: 1},
			{Name: "store.among", Took: 800 * time.Millisecond, Times: 2},
			{Name: "store.find/rows", Took: 2 * time.Minute, Times: 1}},
		Counts: map[string]int64{"rows": 5},
		Notes:  map[string]string{"request": strings.Repeat("é", 200)}}
	var b strings.Builder
	err := show.Slow(&b, []measure.Story{story}, 24, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	check(t, b.String(),
		"02-03 04:05:06 serve.answer 1.2s failed harness=made-up move=find",
		"stages: wait 12µs, store.among 800ms x2, store.find/rows 2m0s",
		"went through: rows 5", "  request:\n    é")
	b.Reset()
	if err := show.Slow(&b, nil, 24, time.UTC); err != nil ||
		b.String() != "nothing slow in the last 24 hours\n" {
		t.Errorf("none gave %q, %v", b.String(), err)
	}
}

// TestStatsBesideLastWeek writes two weeks and the sizes at their ends.
//
//	tests: Stats
//	behaviour: sets this week beside last, with the size karl was
//	ft:id=karl.internal.show.stats
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestStatsBesideLastWeek(t *testing.T) {
	t.Parallel()
	ms := time.Millisecond
	long := "serve.pass/collect.source/store.replace"
	once := func(name string) measure.Stat {
		return measure.Stat{Name: name, Calls: 1, Median: ms, Slow: ms}
	}
	find := func(n int64, median, slow time.Duration) measure.Stat {
		return measure.Stat{Name: "store.find", Tags: "harness=a,move=b",
			Calls: n, Median: median, Slow: slow}
	}
	failing := find(1200, 5*ms, 25*ms)
	failing.Counts = map[string]int64{"failed": 2}
	lost := measure.Stat{Name: "measure",
		Counts: map[string]int64{"dropped": 4}}
	got := serve.Stats{
		This: []measure.Stat{lost, failing, once(long)},
		Last: []measure.Stat{find(9, ms, 2500*time.Microsecond),
			once("only.then")},
		Size: map[string]int64{"events": 12345, "bytes.events": 1e6},
		Then: map[string]int64{"events": 1000}}
	var b strings.Builder
	if err := show.Stats(&b, got, true); err != nil {
		t.Fatal(err)
	}
	check(t, b.String(), "this week", "last week",
		"store.find                       1,200     5ms    25ms       9"+
			"     1ms   2.5ms\n  harness=a move=b failed 2\n",
		"only.then                            -       -       -       1",
		long+"\n", "measure\n  dropped 4\n",
		"events                                              12,345         1,000",
		"1.0 MB             -\n")
}

// TestNoStatsYet writes a karl with nothing measured.
//
//	tests: Stats
//	behaviour: says so when nothing has been measured
//	anti-test of: TestStatsBesideLastWeek
//	ft:id=karl.internal.show.no_stats
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestNoStatsYet(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	err := show.Stats(&b, serve.Stats{}, false)
	if err != nil || b.String() != "nothing is measured yet\n" {
		t.Errorf("got %q, %v", b.String(), err)
	}
}

// TestStagesAreLeftOutUnlessAsked writes the same stats without them.
//
//	tests: Stats
//	behaviour: lists operations alone unless the stages are asked for
//	ft:id=karl.internal.show.stages
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestStagesAreLeftOutUnlessAsked(t *testing.T) {
	t.Parallel()
	got := serve.Stats{This: []measure.Stat{
		{Name: "store.get", Calls: 1}, {Name: "store.get/rows", Calls: 1}}}
	for _, stages := range []bool{false, true} {
		var b strings.Builder
		if err := show.Stats(&b, got, stages); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(b.String(), "store.get/rows") != stages ||
			!strings.Contains(b.String(), "store.get ") {
			t.Errorf("stages %v gave:\n%s", stages, b.String())
		}
	}
}

// TestALongStoryIsCut writes a story of more stages than are shown.
//
//	tests: Slow
//	behaviour: writes the longest stages and counts the rest
//	ft:id=karl.internal.show.long_story
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestSlowTellsTheStory
//	added: 2026-12-23
func TestALongStoryIsCut(t *testing.T) {
	t.Parallel()
	story := measure.Story{Name: "made.up", At: base}
	for i := range 20 {
		story.Stages = append(story.Stages, measure.Part{
			Name: "s" + string(rune('a'+i)), Times: 1,
			Took: time.Duration(20-i) * time.Millisecond})
	}
	var b strings.Builder
	err := show.Slow(&b, []measure.Story{story}, 1, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	check(t, b.String(), "stages: sa 20ms, sb 19ms,", "and 8 shorter")
	if strings.Contains(b.String(), "sm ") {
		t.Errorf("a short stage was written:\n%s", b.String())
	}
}

// TestTimesPastTheLastBucket writes times beyond any edge, and one at the
// last.
//
//	tests: Stats, took
//	behaviour: a time past the last bucket is said to be over it
//	ft:id=karl.internal.show.over
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestStatsBesideLastWeek
//	added: 2026-12-23
func TestTimesPastTheLastBucket(t *testing.T) {
	t.Parallel()
	last := measure.Buckets[len(measure.Buckets)-1]
	// What measure reads back for the bucket with no upper edge.
	beyond := time.Duration(math.MaxInt64).Truncate(time.Microsecond)
	var b strings.Builder
	err := show.Stats(&b, serve.Stats{This: []measure.Stat{{
		Name: "serve.pass", Calls: 3, Median: last, Slow: beyond}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	check(t, b.String(), "       3  4h0m0s over 4h       -")
}
