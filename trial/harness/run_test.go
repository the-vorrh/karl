// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package harness_test

import (
	"context"
	"testing"

	"github.com/the-vorrh/karl/trial/harness"
	"github.com/the-vorrh/karl/trial/harness/harnessmock"
	"go.uber.org/mock/gomock"
)

// costing is a mock harness whose every run costs the same.
func costing(
	t *testing.T, times int, cost float64, priced bool,
) *harnessmock.MockHarness {
	h := harnessmock.NewMockHarness(gomock.NewController(t))
	h.EXPECT().Name().AnyTimes().Return("made")
	h.EXPECT().Run(gomock.Any(), gomock.Any(), 0.25).Times(times).Return(
		harness.Transcript{Cost: cost, Priced: priced, Reply: "r"})
	return h
}

// TestATrialStopsAtItsBudget puts more questions than there is money for.
//
//	tests: Trial
//	behaviour: starts a run only while its whole limit can be paid for
//	ft:id=karl.trial.harness.budget
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestATrialStopsAtItsBudget(t *testing.T) {
	t.Parallel()
	asks := make([]harness.Ask, 20)
	for name, c := range map[string]struct {
		cost   float64
		priced bool
		atonce int
		ran    int
		spent  float64
	}{
		// Each leaves a quarter to start on until 0.80 is gone.
		"priced":   {0.10, true, 1, 8, 0.80},
		"several":  {0.10, true, 4, 8, 0.80},
		"unpriced": {0, false, 3, 4, 1.00},
	} {
		h := costing(t, c.ran, c.cost, c.priced)
		money := harness.Budget{All: 1, Each: 0.25, Atonce: c.atonce}
		runs, spent := harness.Trial(context.Background(), h, asks, money)
		ran := 0
		for _, r := range runs {
			if !r.Skipped {
				ran++
			}
		}
		if ran != c.ran || spent < c.spent-1e-9 || spent > c.spent+1e-9 ||
			len(runs) != 20 {
			t.Errorf("%s: ran %d, spent %v", name, ran, spent)
		}
	}
}

// TestATrialWithMoneyRunsItAll has enough for every question, and then a
// context already ended.
//
//	tests: Trial
//	behaviour: runs every question, and none once told to stop
//	anti-test of: TestATrialStopsAtItsBudget
//	ft:id=karl.trial.harness.budget_enough
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestATrialWithMoneyRunsItAll(t *testing.T) {
	t.Parallel()
	asks := []harness.Ask{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	money := harness.Budget{All: 1, Each: 0.25, Atonce: 2}
	runs, spent := harness.Trial(context.Background(),
		costing(t, 3, 0.01, true), asks, money)
	for i, r := range runs {
		if r.Skipped || r.Ask.ID != asks[i].ID || r.Reply != "r" ||
			r.Harness != "made" {
			t.Errorf("run %d: %+v", i, r)
		}
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	none, gone := harness.Trial(ended, costing(t, 0, 0, true), asks, money)
	if spent < 0.029 || spent > 0.031 || gone != 0 || !none[0].Skipped {
		t.Errorf("spent %v then %v", spent, gone)
	}
}
