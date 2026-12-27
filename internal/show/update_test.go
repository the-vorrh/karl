// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package show

import (
	"strings"
	"testing"

	"github.com/the-vorrh/karl/serve"
)

// TestCameSaysWhatCame writes a look that brought sources in and failed one,
// and a look that found nothing.
//
//	tests: Came
//	behaviour: says what a look brought, what failed, or that nothing came
//	ft:id=karl.internal.show.came
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestCameSaysWhatCame(t *testing.T) {
	t.Parallel()
	failed := []serve.Failure{{Origin: "made.jsonl", Reason: "bad"}}
	for name, c := range map[string]struct {
		came      serve.Came
		has, lack []string
	}{
		"something": {serve.Came{Sessions: 3, Events: 12,
			Failed: failed, Trouble: []string{"no database"}},
			[]string{"3 sources, 12 new events", "made.jsonl",
				"no database"}, []string{"nothing new"}},
		"nothing": {serve.Came{}, []string{"nothing new"},
			[]string{"trouble", "failed"}},
	} {
		var b strings.Builder
		if err := Came(&b, c.came); err != nil {
			t.Fatal(err)
		}
		for _, want := range c.has {
			if !strings.Contains(b.String(), want) {
				t.Errorf("%s lacks %q: %s", name, want, b.String())
			}
		}
		for _, not := range c.lack {
			if strings.Contains(b.String(), not) {
				t.Errorf("%s has %q: %s", name, not, b.String())
			}
		}
	}
}
