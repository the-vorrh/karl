package topic

import (
	"math"
	"time"

	"github.com/the-vorrh/karl/search"
)

const (
	// enough is how alike an exchange must be to be kept, from 0 to 1, when
	// it follows after usual, and step what each wider multiplies it by.
	// Both were settled by looking at where real talks were cut.
	enough = 0.12
	step   = 0.7
	// usual is a silence that asks no more and no less than enough.
	usual = 30 * time.Minute
	// recent is how many of the last kept an exchange is held against.
	recent = 3
	// anchor is how much more the first exchange counts than one of those,
	// so that a drift does not go anywhere at all.
	anchor = 2
	// patience is how many must fall short in a row to end it.
	patience = 2
	// margin is how many more are taken each side for each wider, whatever
	// they say, so that asking for more always gives it.
	margin = 2
)

// Exchange is what one said and what was answered.
type Exchange struct {
	// From and To are when it began and ended.
	From, To time.Time
	// Text is its words.
	Text string
}

// End is why a side stops where it does.
type End int

const (
	// Edge is where what was given runs out.
	Edge End = iota
	// Words is where the words change.
	Words
	// Silence is where the words would have done, had they come sooner.
	Silence
)

// Talk is a run of exchanges, From to To, both in it, and why it stops.
type Talk struct {
	From, To      int
	Before, After End
}

// Around finds the talk that the exchange at is in. The wider it is asked
// for, from 1, the less alike its exchanges need be, and the more are taken
// past where it stops.
func Around(all []Exchange, at, wider int) Talk {
	wider = max(wider, 1) - 1
	g := grower{all: all, vectors: vectors(all),
		least: enough * math.Pow(step, float64(wider))}
	var t Talk
	t.From, t.Before = g.grow(at, -1)
	t.To, t.After = g.grow(at, 1)
	if t.From -= margin * wider; t.From <= 0 {
		t.From, t.Before = 0, Edge
	}
	if last := len(all) - 1; t.To+margin*wider >= last {
		t.To, t.After = last, Edge
	} else {
		t.To += margin * wider
	}
	return t
}

// grower steps outward through exchanges.
type grower struct {
	all     []Exchange
	vectors []vector
	least   float64
}

// grow steps one way until too little is shared, and says how far it got.
func (g grower) grow(at, step int) (last int, why End) {
	last, missed := at, 0
	for i := at + step; i >= 0 && i < len(g.all); i += step {
		alike := g.vectors[i].cosine(g.kept(at, last, step))
		if alike >= g.least*patient(g.silence(i-step, i)) {
			last, missed, why = i, 0, Edge
			continue
		}
		if missed == 0 {
			why = Words
			if alike >= g.least {
				why = Silence
			}
		}
		if missed++; missed == patience {
			return last, why
		}
	}
	return last, Edge
}

// kept adds up the last few kept, back towards where it began, and where it
// began.
func (g grower) kept(at, last, step int) vector {
	sum := vector{}
	for word, weight := range g.vectors[at] {
		sum[word] = anchor * weight
	}
	for i := range recent {
		j := last - i*step
		if (j-at)*step < 0 {
			break
		}
		for word, weight := range g.vectors[j] {
			sum[word] += weight
		}
	}
	return sum
}

// silence is how long nothing was said between two exchanges.
func (g grower) silence(i, j int) time.Duration {
	i, j = min(i, j), max(i, j)
	return max(g.all[j].From.Sub(g.all[i].To), 0)
}

// patient is how much more is asked after a silence: half after none, as
// much as enough after the usual, and a half more each time it doubles.
func patient(silence time.Duration) float64 {
	return (1 + math.Log2(1+silence.Hours()/usual.Hours())) / 2
}

// vector is how much each word of a text counts.
type vector map[string]float64

// vectors weighs the words of each exchange: more for one said often in it,
// though not in proportion, and more for one said in few of them.
func vectors(all []Exchange) []vector {
	got, in := make([]vector, len(all)), map[string]float64{}
	for i, e := range all {
		got[i] = vector{}
		for _, word := range search.Words(e.Text) {
			got[i][word]++
		}
		for word := range got[i] {
			in[word]++
		}
	}
	for _, v := range got {
		for word, n := range v {
			v[word] = (1 + math.Log(n)) *
				math.Log(float64(1+len(all))/in[word])
		}
	}
	return got
}

// cosine is how alike two are, from 0 to 1.
func (v vector) cosine(w vector) float64 {
	both, size := 0.0, v.size()*w.size()
	for word, weight := range v {
		both += weight * w[word]
	}
	if size == 0 {
		return 0
	}
	return both / size
}

// size is a vector's length.
func (v vector) size() float64 {
	sum := 0.0
	for _, weight := range v {
		sum += weight * weight
	}
	return math.Sqrt(sum)
}
