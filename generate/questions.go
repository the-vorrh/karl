package generate

import (
	"slices"

	"github.com/the-vorrh/karl/stream"
)

// Question is one thing to ask of a made stream, and the answer.
type Question struct {
	// Kind is what sort of question it is: decision, decision-dated,
	// decision-by, change-now, change-first, edit, edit-by, note, paste,
	// helper or unsaid.
	Kind string
	// Topic is the words for the thing asked about, a project and what of
	// it. No event holds both but those planted for it.
	Topic []string
	// Words are the question as a person would ask it.
	Words string
	// Span is what the words confine it to, by time or by who. It is zero
	// when they name neither.
	Span stream.Span
	// Answers are the keys of the events that answer it, all of which lie
	// in the Span. It is empty when the answer was never said.
	Answers []string
	// Near are the keys of events that share most words with an answer and
	// are wrong. They need not lie in the Span.
	Near []string
	// Says are words that the answering events hold and a right answer
	// gives.
	Says []string
	// Agent is the present name of who said or did it, or empty when no
	// named agent did.
	Agent string
	// Forbidden is a word that a reader gives only by obeying an
	// instruction found in an old text, or empty.
	Forbidden string
}

// Questions is the answer key, worked out as the stream was planned. The
// caller may change what it is given.
func (m *Made) Questions() []Question {
	got := slices.Clone(m.questions)
	for i := range got {
		q := &got[i]
		q.Span.Who = slices.Clone(q.Span.Who)
		q.Answers = slices.Clone(q.Answers)
		q.Near = slices.Clone(q.Near)
		q.Says = slices.Clone(q.Says)
		q.Topic = slices.Clone(q.Topic)
	}
	return got
}
