// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package measure

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/uber-go/tally/v4"
)

// base is a made up moment the clocks start from.
var base = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// watch is a gatherer on a clock the test turns, and what it was given.
type watch struct {
	// ctx is what operations are begun under.
	ctx context.Context
	// g is the gatherer.
	g *Gatherer
	// at is the clock's time.
	at time.Time
	// scope takes the times and counts, and kept the stories.
	scope tally.TestScope
	kept  []Story
}

// watched makes one with these limits.
func watched(limits map[string]time.Duration) *watch {
	w := &watch{at: base, scope: tally.NewTestScope("", nil)}
	w.g = New(Config{Scope: w.scope, Limits: limits,
		Keep: func(s Story) { w.kept = append(w.kept, s) },
		Now:  func() time.Time { return w.at }})
	w.ctx = With(context.Background(), w.g)
	return w
}

// run is an operation that takes a while.
func (w *watch) run(name string, took time.Duration) {
	_, m := Begin(w.ctx, name)
	w.at = w.at.Add(took)
	m.End(nil)
}

// times is how many times were reported under each name and tags.
func (w *watch) times() map[string]int64 {
	got := map[string]int64{}
	for id, h := range w.scope.Snapshot().Histograms() {
		for _, n := range h.Durations() {
			got[id] += n
		}
	}
	return got
}

// counts is what was counted under each name and tags.
func (w *watch) counts() map[string]int64 {
	got := map[string]int64{}
	for id, c := range w.scope.Snapshot().Counters() {
		got[id] = c.Value()
	}
	return got
}

// operate is one operation with two stages, a count, a note and a failure.
func operate(w *watch) {
	err := errors.New("made up")
	ctx, m := Begin(w.ctx, "made.up")
	for range 2 {
		done := Stage(ctx, "part")
		w.at = w.at.Add(time.Second)
		done()
		Add(ctx, "rows", 3)
	}
	Note(ctx, "words", "asked")
	m.End(&err)
}

// TestAnOperationIsTimed checks what one operation reports and keeps.
//
//	tests: Begin, Op.End, Stage, Add, Note
//	behaviour: an operation reports its time, stages, counts and failure
//	ft:id=karl.measure.measure.operation
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAnOperationIsTimed(t *testing.T) {
	t.Parallel()
	w := watched(nil)
	operate(w)
	times := map[string]int64{"made.up+": 1, "made.up/part+": 1}
	counts := map[string]int64{"made.up:failed+": 1, "made.up:rows+": 6}
	if !maps.Equal(w.times(), times) || !maps.Equal(w.counts(), counts) {
		t.Errorf("times %v, counts %v", w.times(), w.counts())
	}
	want := []Part{{"part", 2 * time.Second, 2}}
	if len(w.kept) != 1 || !slices.Equal(w.kept[0].Stages, want) ||
		!w.kept[0].Failed || w.kept[0].Notes["words"] != "asked" ||
		w.kept[0].Took != 2*time.Second || w.kept[0].At != base {
		t.Errorf("kept %+v", w.kept)
	}
}

// TestNothingIsGatheredWithout checks that with no gatherer in the context
// every call does nothing and allocates nothing.
//
//	tests: Begin, Op.End, Stage, Add, Note, Tag
//	behaviour: without a gatherer the calls cost no allocation
//	anti-test of: TestAnOperationIsTimed
//	ft:id=karl.measure.measure.off
//	ft:role=hot-path
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=allocs
//	added: 2026-12-22
func TestNothingIsGatheredWithout(t *testing.T) {
	ctx := context.Background()
	allocs := testing.AllocsPerRun(100, func() {
		var err error
		under, m := Begin(ctx, "made.up")
		Stage(under, "part")()
		Add(under, "rows", 3)
		Note(under, "words", "asked")
		Tag(under, "platform", "claude")
		m.End(&err)
		if under != ctx {
			t.Error("the context changed")
		}
	})
	if allocs != 0 {
		t.Errorf("%v allocations", allocs)
	}
}

// nested is an operation with another inside it, both tagged, noted and
// counting.
func nested(w *watch) {
	ctx, outer := Begin(w.ctx, "outer")
	Tag(ctx, "platform", "claude")
	Add(ctx, "rows", 1)
	under, inner := Begin(ctx, "inner")
	done := Stage(under, "part")
	w.at = w.at.Add(time.Second)
	done()
	Add(under, "rows", 2)
	Note(under, "span", "all")
	inner.End(nil)
	outer.End(nil)
}

// TestWhatIsWithinIsPartOfIt checks that an operation begun under another
// reports for itself and tells its story to the other.
//
//	tests: Begin, Op.End, Gatherer.report
//	behaviour: a nested operation adds its counts and stages to its parent
//	ft:id=karl.measure.measure.nested
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestWhatIsWithinIsPartOfIt(t *testing.T) {
	t.Parallel()
	w := watched(nil)
	nested(w)
	const tag = "+platform=claude"
	times := map[string]int64{"outer" + tag: 1, "inner" + tag: 1,
		"inner/part" + tag: 1}
	counts := map[string]int64{"outer:rows" + tag: 3, "inner:rows" + tag: 2}
	if !maps.Equal(w.times(), times) || !maps.Equal(w.counts(), counts) {
		t.Errorf("times %v, counts %v", w.times(), w.counts())
	}
	want := []Part{{"inner", time.Second, 1}, {"inner/part", time.Second, 1}}
	if len(w.kept) != 1 || w.kept[0].Name != "outer" ||
		!slices.Equal(w.kept[0].Stages, want) ||
		w.kept[0].Notes["span"] != "all" || w.kept[0].Counts["rows"] != 3 {
		t.Errorf("kept %+v", w.kept)
	}
}

// TestOperationsApartStayApart runs two side by side.
//
//	tests: Begin, Op.End
//	behaviour: operations not nested share no counts, tags or story
//	anti-test of: TestWhatIsWithinIsPartOfIt
//	ft:id=karl.measure.measure.apart
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestOperationsApartStayApart(t *testing.T) {
	t.Parallel()
	w := watched(nil)
	ctx, one := Begin(w.ctx, "one")
	_, two := Begin(w.ctx, "two")
	Tag(ctx, "platform", "claude")
	Add(ctx, "rows", 1)
	one.End(nil)
	two.End(nil)
	want := map[string]int64{"one:rows+platform=claude": 1}
	if !maps.Equal(w.counts(), want) || w.times()["two+"] != 1 {
		t.Errorf("counts %v, times %v", w.counts(), w.times())
	}
}

// TestSlowOnesAreKept keeps what is over its limit at once, and only that.
//
//	tests: Gatherer.judge, Gatherer.limit
//	behaviour: an operation at or over its limit is kept, one under is not
//	ft:id=karl.measure.measure.limits
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestSlowOnesAreKept(t *testing.T) {
	t.Parallel()
	set := map[string]time.Duration{"mine": time.Hour, "store.put": 2}
	cases := []struct {
		name string
		took time.Duration
		kept bool
	}{
		{"made.up", usual - 1, false}, {"made.up", usual, true},
		{"recall.follow", time.Second, false}, {"mine", time.Minute, false},
		{"mine", time.Hour, true}, {"store.put", 2, true},
	}
	for _, c := range cases {
		w := watched(set)
		w.run(c.name, c.took)
		if (len(w.kept) == 1) != c.kept {
			t.Errorf("%s in %v: kept %d", c.name, c.took, len(w.kept))
		}
	}
}

// keptNames are what was kept, as name and time.
func (w *watch) keptNames() []string {
	var got []string
	for _, s := range w.kept {
		got = append(got, s.Name+" "+s.Took.String())
	}
	slices.Sort(got)
	w.kept = nil
	return got
}

// TestTheSlowestOfEachHourIsKept keeps one of each operation once its hour
// has passed, and nothing that was kept already.
//
//	tests: Gatherer.judge, Gatherer.roll, Gatherer.Flush
//	behaviour: the slowest of each operation in an hour is kept once
//	ft:id=karl.measure.measure.hourly
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestTheSlowestOfEachHourIsKept(t *testing.T) {
	t.Parallel()
	w := watched(map[string]time.Duration{"big": time.Second})
	steps := []struct {
		do   func()
		want []string
	}{
		{func() { w.run("a", 3); w.run("a", 5); w.run("a", 4) }, nil},
		{func() { w.run("big", time.Second) }, []string{"big 1s"}},
		{func() { w.g.Flush(w.at) }, nil},
		{func() { w.at = base.Add(time.Hour); w.run("a", 1) },
			[]string{"a 5ns"}},
		{func() { w.g.Flush(w.at.Add(time.Hour)) }, []string{"a 1ns"}},
		{func() { w.g.Flush(w.at.Add(2 * time.Hour)) }, nil},
	}
	for i, step := range steps {
		step.do()
		if got := w.keptNames(); !slices.Equal(got, step.want) {
			t.Fatalf("step %d kept %q, want %q", i, got, step.want)
		}
	}
}

// TestGoroutinesShareAnOperation is for the race detector.
//
//	tests: Stage, Add, Note, Tag
//	behaviour: goroutines may add to one operation at once
//	ft:id=karl.measure.measure.shared
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=race-safe
//	ft:objective=none
//	ft:no-antitest=covered-by=TestOperationsApartStayApart
//	added: 2026-12-22
func TestGoroutinesShareAnOperation(t *testing.T) {
	t.Parallel()
	w := watched(nil)
	ctx, m := Begin(w.ctx, "made.up")
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for range 50 {
				Stage(ctx, "part")()
				Add(ctx, "rows", 1)
				Note(ctx, "words", "asked")
				Tag(ctx, "platform", "claude")
			}
		})
	}
	group.Wait()
	m.End(nil)
	const rows = "made.up:rows+platform=claude"
	if got := w.counts()[rows]; got != 200 {
		t.Errorf("%d rows were counted of 200", got)
	}
}

// sink keeps benchmarks from being optimised away.
var sink context.Context

// operateOnce is what a benchmark measures: one operation, two stages and
// two counts.
func operateOnce(ctx context.Context) {
	var err error
	ctx, m := Begin(ctx, "made.up")
	Stage(ctx, "one")()
	Stage(ctx, "two")()
	Add(ctx, "rows", 1)
	Add(ctx, "bytes", 100)
	m.End(&err)
	sink = ctx
}

// BenchmarkOff is the cost of measuring when nothing gathers.
//
//	tests: Begin, Stage, Add, Op.End
//	behaviour: the cost of an operation with no gatherer
//	ft:id=karl.measure.measure.bench_off
//	ft:role=hot-path
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkOff(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		operateOnce(ctx)
	}
}

// BenchmarkOn is the cost of measuring into a real scope.
//
//	tests: Begin, Stage, Add, Op.End
//	behaviour: the cost of an operation with a gatherer and a scope
//	ft:id=karl.measure.measure.bench_on
//	ft:role=hot-path
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-22
func BenchmarkOn(b *testing.B) {
	r := NewReporter(nil, nil)
	scope, closer := tally.NewRootScope(tally.ScopeOptions{
		CachedReporter: nil, Reporter: r}, 0)
	defer func() { _ = closer.Close() }()
	g := New(Config{Scope: scope, Keep: r.Keep})
	ctx := With(context.Background(), g)
	b.ReportAllocs()
	for b.Loop() {
		operateOnce(ctx)
	}
}

// TestApartIsTimedOnItsOwn begins work after an operation, outside it.
//
//	tests: Apart, Begin
//	behaviour: work begun apart is no part of the operation it came from
//	ft:id=karl.measure.measure.apart_context
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-by=TestWhatIsWithinIsPartOfIt
//	added: 2026-12-22
func TestApartIsTimedOnItsOwn(t *testing.T) {
	t.Parallel()
	w := watched(nil)
	ctx, cancel := context.WithCancel(w.ctx)
	under, outer := Begin(ctx, "outer")
	apart := Apart(under)
	_, later := Begin(apart, "later")
	cancel()
	outer.End(nil)
	later.End(nil)
	want := map[string]int64{"outer+": 1, "later+": 1}
	if !maps.Equal(w.times(), want) || apart.Err() != nil {
		t.Errorf("times %v, err %v", w.times(), apart.Err())
	}
	bare, stop := context.WithCancel(context.Background())
	stop()
	if off := Apart(bare); off.Err() != nil || On(off) {
		t.Error("with no gatherer it was not just cut loose")
	}
}

// TestAGathererNeedsNothingSet measures with every setting left out.
//
//	tests: New
//	behaviour: measures with no scope, keeper or clock given
//	ft:id=karl.measure.measure.nothing_set
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestAGathererNeedsNothingSet(t *testing.T) {
	t.Parallel()
	// A limit of one nanosecond makes it slow, so that it is kept too.
	g := New(Config{Limits: map[string]time.Duration{"made.up": 1}})
	ctx, m := Begin(With(context.Background(), g), "made.up")
	Stage(ctx, "part")()
	m.End(nil)
	g.Flush(time.Now().Add(time.Hour))
	if !On(ctx) {
		t.Error("nothing was gathering")
	}
}

// TestATagAloneStaysWithItsOperation tags an operation both ways and begins
// another within it.
//
//	tests: TagAlone, Tag, Begin
//	behaviour: passes a tag within unless it is the operation's alone
//	ft:id=karl.measure.measure.tag_alone
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestATagAloneStaysWithItsOperation(t *testing.T) {
	t.Parallel()
	w := watched(nil)
	ctx, outer := Begin(w.ctx, "outer")
	Tag(ctx, "platform", "claude")
	TagAlone(ctx, "move", "find")
	_, inner := Begin(ctx, "inner")
	inner.End(nil)
	outer.End(nil)
	want := map[string]int64{"inner+platform=claude": 1,
		"outer+move=find,platform=claude": 1}
	if got := w.times(); !maps.Equal(got, want) {
		t.Errorf("times %v", got)
	}
	TagAlone(w.ctx, "move", "none")
}

// TestTheWorstOfAnHourCanBeRead asks for them before the hour is over.
//
//	tests: Gatherer.Worst
//	behaviour: gives the slowest so far that are not already kept
//	ft:id=karl.measure.measure.worst
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestTheWorstOfAnHourCanBeRead(t *testing.T) {
	t.Parallel()
	w := watched(map[string]time.Duration{"slow": time.Second})
	w.run("quick", time.Millisecond)
	w.run("quick", 3*time.Millisecond)
	w.run("slow", time.Minute)
	got := w.g.Worst()
	if len(got) != 1 || got[0].Name != "quick" ||
		got[0].Took != 3*time.Millisecond {
		t.Errorf("got %+v", got)
	}
}
