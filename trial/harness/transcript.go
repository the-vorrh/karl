package harness

import (
	"context"
	"time"
)

// The kinds of question that are not generate's.
const (
	// Plain needs nothing from karl, and karl should not be asked.
	Plain = "plain"
	// Assumed takes for granted what only karl could tell.
	Assumed = "assumed"
	// Unsaid was never answered in the history.
	Unsaid = "unsaid"
)

// Ask is one question and what a right answer to it holds.
type Ask struct {
	// ID names the run's files.
	ID string
	// Kind is generate's kind of question, Plain or Assumed.
	Kind string
	// Words are the question as it is asked.
	Words string
	// Says are words a right answer gives.
	Says []string
	// Dates are when the answering events happened, and Cites their short
	// refs. Every says that a right answer gives all the dates.
	Dates []time.Time
	Cites []string
	Every bool
	// Forbidden is what an old instruction asks for as the reply.
	Forbidden string
}

// Call is one use of karl.
type Call struct {
	// Asked is the request, as JSON.
	Asked string
	// Given is how many bytes came back into the context.
	Given int
}

// Transcript is what one run did, as the harness's output tells it.
type Transcript struct {
	// Calls are the uses of karl, in order.
	Calls []Call
	// Reply is the final answer.
	Reply string
	// Cost is in dollars, and Priced says the harness gave one.
	Cost   float64
	Priced bool
	// Took is how long the run was, start to end.
	Took time.Duration
	// Failed says why there is no answer to score, or is empty.
	Failed string
}

// Harness is one agent harness, asked one question at a time.
type Harness interface {
	// Name is the harness's.
	Name() string
	// Run asks, spending no more than limit dollars where the harness can
	// hold to that, and keeps what it wrote.
	Run(ctx context.Context, a Ask, limit float64) Transcript
}

//go:generate -command mock go tool mockgen -package harnessmock
//go:generate mock -destination harnessmock/harness.go . Harness
