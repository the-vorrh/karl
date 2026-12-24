package harness

// The runs of a trial: several at a time, and no more than it may spend.

import (
	"context"
	"sync"
)

// Run is one question put to one harness.
type Run struct {
	Ask     Ask
	Harness string
	Transcript
	Score
	// Skipped says the budget was spent before its turn.
	Skipped bool
}

// Budget is what a trial may spend.
type Budget struct {
	// All is the most for the trial, and Each the most for one run, in
	// dollars.
	All, Each float64
	// Atonce is how many runs go on together.
	Atonce int
}

// purse keeps count of the money, among runs that go on together.
type purse struct {
	mu    sync.Mutex
	freed *sync.Cond
	// spent is gone, and held is set aside for runs under way.
	spent, held float64
}

// take sets aside the price of one run, waiting for those under way to give
// back what they did not use, and says whether there is enough.
func (p *purse) take(b Budget) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	// A millionth of a dollar is slack for the sums' rounding.
	for p.spent+p.held+b.Each > b.All+1e-6 {
		if p.held == 0 {
			return false
		}
		p.freed.Wait()
	}
	p.held += b.Each
	return true
}

// pay counts what a run cost. One that gave no price is counted at all
// that was set aside for it.
func (p *purse) pay(b Budget, t Transcript) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cost := t.Cost
	if !t.Priced {
		cost = b.Each
	}
	p.held -= b.Each
	p.spent += cost
	p.freed.Broadcast()
}

// Trial puts every question to the harness while there is money, and gives
// the runs in the order of the questions, with what was spent.
func Trial(
	ctx context.Context, h Harness, asks []Ask, b Budget,
) ([]Run, float64) {
	p := &purse{}
	p.freed = sync.NewCond(&p.mu)
	runs := make([]Run, len(asks))
	free := make(chan struct{}, max(b.Atonce, 1))
	var group sync.WaitGroup
	for i, a := range asks {
		runs[i] = Run{Ask: a, Harness: h.Name()}
		free <- struct{}{}
		if ctx.Err() != nil || !p.take(b) {
			runs[i].Skipped = true
			<-free
			continue
		}
		group.Go(func() {
			defer func() { <-free }()
			t := h.Run(ctx, a, b.Each)
			p.pay(b, t)
			runs[i].Transcript, runs[i].Score = t, Judge(a, t)
		})
	}
	group.Wait()
	return runs, p.spent
}
