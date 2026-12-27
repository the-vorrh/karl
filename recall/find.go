package recall

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// snippetBytes is the longest snippet Find makes.
const snippetBytes = 200

// Found is one moment, shown by its best match.
type Found struct {
	store.Stored
	// Session is the key of the session the moment is in, or empty.
	Session string
	// Score is the best match's. Higher is better.
	Score float64
	// Matched has the query terms found in the best match.
	Matched []string
	// Lacks are the things asked that the best match has in no form.
	Lacks []string
	// Snippet is a short stretch of its words around them.
	Snippet string
	// Matches counts the events that matched in this moment.
	Matches int
	// First and Last are the times of the first and last of them, or zero.
	First, Last time.Time
	// Repeats counts other moments whose best says exactly the same, which
	// are left out.
	Repeats int
	// Also lists other matches that say exactly what the best does, newest
	// first, up to a few, and More counts the rest.
	Also []Said
	More int
}

// Answer is the best of what matched, and how much did.
type Answer struct {
	// Found is best first.
	Found []Found
	// Total counts every event that matched in the span.
	Total int
	// Moments counts the moments they make.
	Moments int
	// Tally breaks the events down so that the question can be narrowed.
	// It is filled only when some moments are not accounted for by Found.
	Tally store.Tally
	// Complete says some match had everything asked. An answer without it
	// may still be worth reading, and is not to be taken for more.
	Complete bool
	// Absent are the things asked that no match in the span has at all.
	Absent []string
	// Damaged counts events that could not be read: for a search, in all
	// that was followed, and for an empty query, among the newest. The
	// answer may be missing something if it is not zero.
	Damaged int
	// Helpers counts the matches that are only subagents', which a span
	// without them leaves out. It is not counted for an empty query.
	Helpers int
	// Unsigned counts the matches with no known sender, when a person's
	// words are asked and theirs may be among them.
	Unsigned int
	// Rereading says part of the index was being read again when this was
	// answered, so that matches may be missing from it.
	Rereading bool
	// Lookups counts the matches left out for being calls that only
	// looked into history.
	Lookups int
}

// Find searches the span for the query and gives at most limit moments. It
// answers from what Follow has read. An empty query gives the newest
// moments of the span, from the store.
func (r *Recall) Find(
	ctx context.Context, query string, span stream.Span, limit int,
) (answer Answer, err error) {
	ctx, m := measure.Begin(ctx, "recall.find")
	defer m.End(&err)
	measure.Note(ctx, "words", query)
	noteSpan(ctx, span)
	switch {
	case strings.TrimSpace(query) != "":
		answer, err = r.match(ctx, query, span, limit)
	case len(span.Said) > 0:
		answer, err = r.lastSaid(ctx, span, limit)
	default:
		answer, err = r.latest(ctx, span, limit)
	}
	answer.Rereading = answer.Rereading || r.Rereading()
	measure.Add(ctx, "moments", int64(answer.Moments))
	measure.Add(ctx, "lines", int64(len(answer.Found)))
	return answer, err
}

// lacking lists the asks whose bits are not set.
func lacking(asks []string, has uint64) []string {
	var lacks []string
	for i, ask := range asks {
		if has&(1<<i) == 0 {
			lacks = append(lacks, ask)
		}
	}
	return lacks
}

// given counts the moments that what was found accounts for.
func given(found []Found) int {
	n := 0
	for _, f := range found {
		n += 1 + f.Repeats
	}
	return n
}

// unread reports whether an error means that one event cannot be had, and
// not that the store is failing.
func unread(err error) bool {
	return errors.Is(err, store.ErrNotFound) ||
		errors.Is(err, store.ErrDamaged)
}
