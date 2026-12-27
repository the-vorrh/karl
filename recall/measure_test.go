// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/stream"
)

// kept gathers every story: its stages, its counts and its notes.
func kept(into map[string]measure.Story) context.Context {
	always := map[string]time.Duration{}
	for _, name := range []string{"recall.follow", "recall.find",
		"recall.naming", "recall.unreadable"} {
		always[name] = 0
	}
	g := measure.New(measure.Config{Limits: always,
		Keep: func(s measure.Story) { into[s.Name] = s }})
	return measure.With(context.Background(), g)
}

// told is a story's own stages, and its counts, each in order.
func told(s measure.Story) string {
	var stages, counts []string
	for _, p := range s.Stages {
		if !strings.Contains(p.Name, ".") {
			stages = append(stages, p.Name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.Counts)) {
		if name == "events" || name == "ids" || name == "matches" ||
			name == "moments" || name == "lines" {
			counts = append(counts,
				fmt.Sprintf("%s=%d", name, s.Counts[name]))
		}
	}
	slices.Sort(stages)
	return strings.Join(stages, " ") + "; " + strings.Join(counts, " ")
}

// TestMeasured follows, finds, asks for the latest and asks about a path,
// and reads what each told of itself.
//
//	tests: Recall.Follow, Recall.Find, Recall.Naming, noteSpan
//	behaviour: each is timed by its stages, counted, and notes the words
//	ft:id=karl.recall.measure.measured
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestMeasured(t *testing.T) {
	t.Parallel()
	k := real(t)
	_, err := k.store.Put(context.Background(), session("a", ""),
		[]stream.Item{line("a1", 1, turn("otter one")),
			line("a2", 100, turn("otter two")),
			did("c1", 3, 1, "Read", `{"path":"otter.go"}`)})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]measure.Story{}
	ctx := kept(got)
	say := func(name, want string) {
		t.Helper()
		if s := told(got[name]); s != want {
			t.Errorf("%s told %q, want %q", name, s, want)
		}
	}
	if err := k.recall.Follow(ctx); err != nil {
		t.Fatal(err)
	}
	say("recall.follow", "after flush index standing; events=3")
	_, _ = k.recall.Find(ctx, "otter", stream.Span{}, 2)
	say("recall.find", "get group search;"+
		" lines=2 matches=3 moments=3")
	if words := got["recall.find"].Notes["words"]; words != "otter" {
		t.Error("noted words", words)
	}
	_, _ = k.recall.Find(ctx, "", stream.Span{Subs: true}, 2)
	say("recall.find", "get group snippet; lines=2 moments=3")
	_, _ = k.recall.Naming(ctx, Asked{Path: "otter.go"}, stream.Span{}, 2)
	say("recall.naming", "behind get look narrow; lines=1 matches=1")
	notes := got["recall.naming"].Notes
	if notes["path"] != "otter.go" || notes["span"] == "" {
		t.Error("noted", notes)
	}
}
