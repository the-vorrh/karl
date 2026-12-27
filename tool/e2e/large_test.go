// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package e2e_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/karl/tool"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	scopes "github.com/uber-go/tally/v4"
)

// often is how many calls of the added session name one file.
const often = 10_000

// calls is a session of one call naming a file named once, and then many
// naming another, a third of them relative to where the session is.
func calls() stream.Source {
	start := time.Date(2031, 4, 1, 0, 0, 0, 0, time.UTC)
	about := &vulturev1.Session{}
	about.SetId("made-calls")
	about.SetCwd("/made/often")
	items := func(yield func(stream.Item, error) bool) {
		for i := range often + 1 {
			tool, input := "Read", `{"file_path":"/made/often/go.mod"}`
			switch {
			case i == 0:
				input = `{"file_path":"/made/once/rare.go"}`
			case i%3 == 0:
				tool, input = "Bash", `{"command":"cat go.mod"}`
			case i%97 == 0:
				tool = "Edit"
			}
			e := vulturev1.Event_builder{Call: vulturev1.Call_builder{
				Tool: &tool, Input: &input}.Build()}.Build()
			item := stream.Item{Key: fmt.Sprintf("made-call-%d", i),
				Position: int64(i + 1), Event: e,
				Time: start.Add(time.Duration(i) * time.Minute)}
			if !yield(item, nil) {
				return
			}
		}
	}
	return stream.Source{Origin: "made-calls", Stamp: "1", Items: items,
		Session: stream.Session{Key: "claude:made-calls",
			Platform: "claude", About: about}}
}

// grown collects a history of a busy machine's size, with the calls added,
// and follows it. It logs how long each took and how big the index is.
func grown(b *testing.B) tool.Karl {
	b.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, pgtest.Fresh(b))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(s.Close)
	made := generate.New(generate.Plan{Seed: 1, Sessions: 400,
		Events: 200_000, Also: []stream.Source{calls()}})
	start := time.Now()
	got, err := collect.Run(ctx, s, made.Sources())
	if err != nil || got.Failed != 0 {
		b.Fatal(got, err)
	}
	collected := time.Since(start)
	index := filepath.Join(b.TempDir(), "index")
	r, err := recall.Open(ctx, s, index)
	start = time.Now()
	if err == nil {
		err = r.Follow(ctx)
	}
	if err != nil {
		b.Fatal(err)
	}
	info, err := os.Stat(index)
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("collected in %v, followed in %v, index %d bytes",
		collected, time.Since(start), info.Size())
	return tool.Karl{Recall: r, Store: s, Zone: time.UTC}
}

// BenchmarkFile asks which calls named a file: one named once, and one
// named by thousands, however written, of everyone, of one party and in a
// month. A find is beside them to compare, and each is asked measured too.
//
//	tests: tool.Answer, recall.Naming
//	behaviour: times a file answer in a large history
//	ft:id=karl.tool.e2e.benchmark_file
//	ft:role=performance
//	ft:inputs=seeded-rng:1
//	ft:constraints=postgres;logs-telemetry-in-loop
//	ft:objective=latency
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkFile(b *testing.B) {
	k := grown(b)
	for _, c := range []struct {
		name string
		req  tool.Request
	}{
		{"once", tool.Request{File: "/made/once/rare.go"}},
		{"none", tool.Request{File: "/made/once/absent.go"}},
		{"thousands", tool.Request{File: "/made/often/go.mod"}},
		{"thousands-bare", tool.Request{File: "go.mod"}},
		{"thousands-tool", tool.Request{File: "go.mod", Tool: "Edit"}},
		{"thousands-month", tool.Request{File: "go.mod",
			From: "2031-04", To: "2031-04"}},
		{"generated", tool.Request{File: "morning.txt"}},
		{"find", tool.Request{Find: "changing what was settled"}},
	} {
		b.Run(c.name, func(b *testing.B) {
			var answer string
			for b.Loop() {
				answer = tool.Answer(b.Context(), k, c.req)
			}
			b.Log(answer)
		})
		b.Run(c.name+"-measured", func(b *testing.B) {
			g := measure.New(measure.Config{
				Scope: scopes.NewTestScope("", nil)})
			ctx := measure.With(b.Context(), g)
			for b.Loop() {
				tool.Answer(ctx, k, c.req)
			}
		})
		b.Run(c.name+"-index", func(b *testing.B) {
			r, ok := k.Recall.(*recall.Recall)
			if !ok || c.req.File == "" {
				b.Skip("not a file")
			}
			span := stream.Span{Subs: true}
			for b.Loop() {
				_, err := r.Naming(b.Context(),
					recall.Asked{Path: c.req.File, Tool: c.req.Tool},
					span, 6)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
