// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package show

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/sentinel"
	"github.com/the-vorrh/karl/serve"
)

// TestStateListsWhatTheSentinelsSay writes a line for each thing said, by
// sort, and counts what there is no room for.
//
//	tests: State
//	behaviour: lists what the sentinels say, each sort cut short at its cap
//	ft:id=karl.show.sentinels.state_lists_them
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestE2EAPlantedTypeFailsStateUntilKnown
//	added: 2026-12-23
func TestStateListsWhatTheSentinelsSay(t *testing.T) {
	t.Parallel()
	report := sentinel.Report{Faults: []string{"made-up fault"},
		News: []string{"made-up new"}}
	for n := range mostSaid + 3 {
		report.Alarms = append(report.Alarms, fmt.Sprintf("alarm %d", n))
	}
	for n := range mostKept + 3 {
		report.Losses = append(report.Losses, fmt.Sprintf("made-up %d", n))
	}
	var out strings.Builder
	status := serve.Status{Sentinels: report}
	if err := State(&out, status, time.UTC); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"missing: made-up fault\n",
		"alarm: alarm 39\n", "  and 3 more alarm\n", "new: made-up new\n",
		"not kept: made-up 199\n", "  and 3 more not kept\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "alarm 40") ||
		strings.Contains(out.String(), "made-up 200") {
		t.Error("more was written than the caps allow")
	}
}
