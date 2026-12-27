// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/tool"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// growth are the sizes of BenchmarkGrowth, in events, smallest first.
var growth = flag.String("growth", "20000,60000,200000",
	"events at each size of BenchmarkGrowth")

const (
	// runs is how often each question is asked at a size, after once to
	// warm. The middle time of each stage is taken.
	runs = 5
	// steeper is how fast a stage may grow, as a power of the events, and
	// still be taken to grow no faster than they do.
	steeper = 1.1
	// noise is the least a stage takes at the largest size to be marked.
	noise = time.Millisecond
	// far is the size the trend is carried to.
	far = 5_000_000
)

// sizes reads the flag.
func sizes(b *testing.B) []int {
	b.Helper()
	var all []int
	for _, one := range strings.Split(*growth, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(one))
		if err != nil || n <= 0 {
			b.Fatalf("-growth %q", *growth)
		}
		all = append(all, n)
	}
	slices.Sort(all)
	return all
}

// timings are what was measured at one size: of each question's stages the
// time, and how many it matched.
type timings struct {
	took    map[string]time.Duration
	matches map[string]int64
}

// listen gathers the story of every operation under a context.
func listen(ctx context.Context, into *[]measure.Story) context.Context {
	always := map[string]time.Duration{}
	for _, name := range []string{"collect.run", "recall.follow",
		"tool.find", "tool.latest", "tool.file", "tool.pull"} {
		always[name] = 0
	}
	g := measure.New(measure.Config{Limits: always,
		Keep: func(s measure.Story) { *into = append(*into, s) }})
	return measure.With(ctx, g)
}

// stages are a story's time and those of its parts, by name. The store's
// own parts are left to the store, and only its calls kept.
func stages(s measure.Story) map[string]time.Duration {
	got := map[string]time.Duration{"": s.Took}
	for _, p := range s.Stages {
		_, inner, ours := strings.Cut(p.Name, "store.")
		if ours && strings.Contains(inner, "/") {
			continue
		}
		got[p.Name] = p.Took
	}
	return got
}

// middle is the median of each stage over some stories.
func middle(all []measure.Story) map[string]time.Duration {
	took := map[string][]time.Duration{}
	for _, s := range all {
		for name, d := range stages(s) {
			took[name] = append(took[name], d)
		}
	}
	got := map[string]time.Duration{}
	for name, ds := range took {
		slices.Sort(ds)
		got[name] = ds[len(ds)/2]
	}
	return got
}

// add puts what some stories of one question say into the timings.
func (at timings) add(question string, told []measure.Story) {
	for name, d := range middle(told) {
		at.took[strings.TrimSuffix(question+"/"+name, "/")] = d
	}
	last := told[len(told)-1].Counts
	at.matches[question] = last["matches"]
}

// onceNamed is a session of one call, naming a file no other does.
func onceNamed() stream.Source {
	input, name := `{"file_path":"/made/once/rare.go"}`, "Read"
	e := vulturev1.Event_builder{Call: vulturev1.Call_builder{
		Tool: &name, Input: &input}.Build()}.Build()
	items := func(yield func(stream.Item, error) bool) {
		yield(stream.Item{Key: "made-rare", Position: 1, Event: e,
			Time: time.Date(2031, 4, 1, 0, 0, 0, 0, time.UTC)}, nil)
	}
	return stream.Source{Origin: "made-rare", Stamp: "1", Items: items,
		Session: stream.Session{Key: "claude:made-rare",
			Platform: "claude"}}
}

// questions are the same at every size: each move, what stays as rare as it
// was, and what grows with the history.
func questions(w *world) map[string]tool.Request {
	all := map[string]tool.Request{
		"find-planted": {Find: "changing what was settled"},
		"find-filler":  {Find: "garden"},
		"file-once":    {File: "/made/once/rare.go"},
		"file-many":    {File: "morning.txt"},
		"file-all":     {File: "morning.txt", All: true},
		"pull-session": {Pull: w.sources[0].Session.Key},
	}
	for _, q := range w.made.Questions() {
		if q.Kind == "decision-by" {
			all["find-who"] = tool.Request{
				Find: terms(q), Who: []string{q.Agent}}
			all["latest-who"] = tool.Request{Who: []string{q.Agent}}
			all["latest-all"] = tool.Request{
				From: "2031-04-02", All: true}
			break
		}
	}
	return all
}

// followedOne times a follow after one new event, which is what a follow
// mostly is.
func followedOne(
	ctx context.Context, b *testing.B, w *world, told *[]measure.Story,
) []measure.Story {
	b.Helper()
	one := onceNamed()
	one.Session.Key = "claude:made-one"
	for item, err := range one.Items {
		if err == nil {
			item.Key = "made-one"
			_, err = w.store.Put(ctx, one.Session, []stream.Item{item})
		}
		if err != nil {
			b.Fatal(err)
		}
	}
	*told = nil
	if err := w.recall.Follow(ctx); err != nil {
		b.Fatal(err)
	}
	return slices.Clone(*told)
}

// grown builds a history of a size and times collecting it, following it
// and asking it everything.
func grown(b *testing.B, events int) timings {
	b.Helper()
	p := generate.Plan{Seed: 1, Sessions: max(48, events/500),
		Events: events, Also: []stream.Source{onceNamed()}}
	w := opened(b, p)
	at := timings{map[string]time.Duration{}, map[string]int64{}}
	var told []measure.Story
	ctx := listen(b.Context(), &told)
	got, err := collect.Run(ctx, w.store, each(w.sources))
	if err != nil || got.Failed != 0 {
		b.Fatal(got, err)
	}
	// The store analyzes on its own time. Here it is done before asking.
	pgtest.Execute(b, w.url, "ANALYZE events, places, sessions, counts")
	at.add("collect", told[len(told)-1:])
	told = nil
	if err := w.recall.Follow(ctx); err != nil {
		b.Fatal(err)
	}
	at.add("follow", told)
	at.add("follow-one", followedOne(ctx, b, w, &told))
	karl := tool.Karl{Recall: w.recall, Store: w.store, Zone: time.UTC}
	for name, req := range questions(w) {
		tool.Answer(ctx, karl, req)
		told = nil
		for range runs {
			tool.Answer(ctx, karl, req)
		}
		at.add(name, told)
	}
	return at
}

// slope is the power of the events that a time grows as, by the least
// squares line through their logarithms.
func slope(sizes []int, took []time.Duration) float64 {
	var x, y, xy, xx float64
	n := float64(len(sizes))
	for i, size := range sizes {
		a := math.Log(float64(size))
		b := math.Log(float64(max(took[i], time.Microsecond)))
		x, y, xy, xx = x+a, y+b, xy+a*b, xx+a*a
	}
	return (n*xy - x*y) / (n*xx - x*x)
}

// grew is one stage's line: its time at each size, how it grows, where that
// leads, and a mark when it grows faster than the history.
func grew(name string, sizes []int, all []timings) string {
	took := make([]time.Duration, len(sizes))
	line := fmt.Sprintf("%-44s", name)
	for i, at := range all {
		took[i] = at.took[name]
		line += fmt.Sprintf(" %10.2f", took[i].Seconds()*1000)
	}
	if len(sizes) < 2 {
		return line
	}
	power, last := slope(sizes, took), len(sizes)-1
	beyond := float64(far) / float64(sizes[last])
	then := took[last].Seconds() * math.Pow(beyond, max(power, 0))
	line += fmt.Sprintf(" %6.2f %9.2f", power, then)
	if power > steeper && took[last] >= noise {
		line += "  faster than the data"
	}
	return line
}

// table sets the sizes beside each other.
func table(sizes []int, all []timings) string {
	head := fmt.Sprintf("\n%-44s", "stage (ms)")
	for _, size := range sizes {
		head += fmt.Sprintf(" %10d", size)
	}
	head += fmt.Sprintf(" %6s %9s", "power", "s at 5M")
	lines := []string{head}
	last := all[len(all)-1]
	for _, name := range slices.Sorted(maps.Keys(last.took)) {
		lines = append(lines, grew(name, sizes, all))
	}
	for _, name := range slices.Sorted(maps.Keys(last.matches)) {
		line := fmt.Sprintf("%-44s", "matches of "+name)
		for _, at := range all {
			line += fmt.Sprintf(" %10d", at.matches[name])
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// BenchmarkGrowth asks the same questions of karl at several sizes and says
// how each stage grows. Run it with -benchtime=1x -v, which keeps the whole
// table, and -growth for other sizes.
//
//	tests: collect.Run, Recall.Follow, tool.Answer
//	behaviour: reports each stage against the size of the history
//	ft:id=karl.trial.growth
//	ft:role=performance
//	ft:inputs=seeded-rng:1
//	ft:constraints=deterministic;short-gated;clock-sensitive;postgres
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkGrowth(b *testing.B) {
	if testing.Short() {
		b.Skip("large")
	}
	at := sizes(b)
	for b.Loop() {
		var all []timings
		for _, size := range at {
			start := time.Now()
			all = append(all, grown(b, size))
			b.Logf("%d events took %v", size, time.Since(start))
		}
		b.Log(table(at, all))
	}
}
