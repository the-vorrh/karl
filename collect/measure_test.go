// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"context"
	"iter"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/stream"

	"github.com/the-vorrh/karl/collect/collectmock"
	"github.com/the-vorrh/karl/measure"
	"github.com/uber-go/tally/v4"
	"go.uber.org/mock/gomock"
)

// willing is a store that takes anything, and holds no marks but that of
// the source "c", which is "same".
func willing(t *testing.T) Store {
	s := collectmock.NewMockStore(gomock.NewController(t))
	s.EXPECT().Mark(gomock.Any(), "collect:1:c").AnyTimes().
		Return("same", nil)
	s.EXPECT().Mark(gomock.Any(), gomock.Any()).AnyTimes()
	s.EXPECT().SetMark(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	s.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any()).Return(1, nil)
	s.EXPECT().ReplaceFrom(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ stream.Session,
			items iter.Seq2[stream.Item, error]) (int, error) {
			for range items {
			}
			return 0, nil
		})
	return s
}

// TestARunIsTimed runs a growing source, a whole one and one unchanged, and
// reads the stages and counts, divided by platform.
//
//	tests: Run
//	behaviour: a run and each source report their stages and counts
//	ft:id=karl.collect.measure.run
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-by=TestNothingIsGatheredWithout
//	added: 2026-12-22
func TestARunIsTimed(t *testing.T) {
	grows := source("a", "1", false, "x", "y")
	whole := source("b", "1", true, "z")
	unchanged := source("c", "same", false, "w")
	unchanged.Session.Platform = "claude"
	grows.Session.Platform, whole.Session.Platform = "claude", "codex"
	scope := tally.NewTestScope("", nil)
	g := measure.New(measure.Config{Scope: scope})
	_, err := Run(measure.With(t.Context(), g), willing(t),
		each(grows, whole, unchanged))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for id := range maps.Keys(scope.Snapshot().Histograms()) {
		got = append(got, strings.TrimSuffix(id, "+"))
	}
	slices.Sort(got)
	if !slices.Equal(got, timed()) {
		t.Errorf("timed %q\nwant %q", got, timed())
	}
	counts := scope.Snapshot().Counters()
	for name, want := range map[string]int64{
		"items+platform=claude":     2,
		"items+platform=codex":      1,
		"unchanged+platform=claude": 1,
	} {
		got := counts["collect.source:"+name]
		if got == nil || got.Value() != want {
			t.Errorf("%s: %v", name, counts)
		}
	}
}

// timed is every name the run should report.
func timed() []string {
	all := []string{"collect.run", "collect.run/list"}
	for _, platform := range []string{"claude", "codex"} {
		tag := "+platform=" + platform
		for _, name := range []string{"", "/stamp", "/read", "/put"} {
			all = append(all, "collect.source"+name+tag)
		}
	}
	slices.Sort(all)
	return all
}
