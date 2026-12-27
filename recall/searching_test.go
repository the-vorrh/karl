// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"testing"

	"github.com/the-vorrh/karl/stream"
)

// TestNoQuestionIsLeftCounted asks each kind of question that merging gives
// way to, and then looks at how many it believes are still being asked. One
// left over would have every merge wait; one too few, none.
//
//	tests: Recall.match, Recall.lastSaid, Recall.Naming
//	behaviour: an answered question is not counted as still being asked
//	anti-test of: TestAWaitForATurnEndsWithItsContext
//	ft:id=karl.recall.searching.left
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestNoQuestionIsLeftCounted(t *testing.T) {
	t.Parallel()
	p := emptied(t)
	p.put("fox")
	r := fresh(t, p)
	ctx := context.Background()
	typed := stream.Span{Said: []stream.Speaker{stream.Person}}
	for what, ask := range map[string]func() error{
		"words": func() error {
			_, err := r.Find(ctx, "fox", stream.Span{}, 3)
			return err
		},
		"a speaker's latest": func() error {
			_, err := r.Find(ctx, "", typed, 3)
			return err
		},
		"a path": func() error {
			_, err := r.Naming(ctx, Asked{Path: "a.go"}, stream.Span{}, 3)
			return err
		},
	} {
		if err := ask(); err != nil {
			t.Fatal(what, err)
		}
		if n := r.searching.Load(); n != 0 {
			t.Fatal(what, "left", n, "counted")
		}
	}
}
