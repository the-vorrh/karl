package tool

import (
	"context"
	"fmt"
	"slices"

	"github.com/the-vorrh/karl/recall"
)

const (
	// stretchesMost is how many lines a time is told in.
	stretchesMost = 12
	// overMost is the most bytes a time told takes.
	overMost = 2400
)

// told reports whether a request asks only how a time went: from a time,
// with no words to look for.
func (r Request) told() bool {
	return r.Find == "" && r.File == "" && r.Pull == "" &&
		r.From != "" && !r.All
}

// Most is the most bytes the answer to a request takes, when it is a
// listing.
func (r Request) Most() int {
	if r.Mail != "" {
		return mailMost
	}
	if r.told() {
		return overMost
	}
	return findMost
}

// over tells how a time went, a line for each stretch of talk, oldest
// first. It says nothing when no one spoke then.
func (q *question) over(ctx context.Context) (string, error) {
	got, err := q.karl.Recall.Over(ctx, q.span, stretchesMost)
	if err != nil || len(got.Found) == 0 {
		return "", err
	}
	p := sheet{most: overMost, tail: warned(got.Rereading)}
	p.tail = append(p.tail, q.unsigned(got.Unsigned)...)
	for _, f := range got.Found {
		e := q.entryOf(f.Stored, nil)
		if f.Matches > 1 {
			e.note = fmt.Sprintf(" [%d said, to %s]", f.Matches,
				f.Last.In(q.zone).Format("15:04"))
			e.brief = e.note
		}
		p.lines = append(p.lines, e)
	}
	p.tail = append(p.tail, q.closer(got))
	return p.render(), nil
}

// closer says how much was said, and how to see more of it.
func (q *question) closer(got recall.Answer) string {
	text := plural(got.Total, "turn", "turns")
	if left := got.Moments - len(got.Found); left > 0 {
		text += fmt.Sprintf(", with %s left out",
			plural(left, "shorter stretch", "shorter stretches"))
	}
	longest := slices.MaxFunc(got.Found, func(a, b recall.Found) int {
		return a.Matches - b.Matches
	})
	if longest.Matches < 2 {
		return text
	}
	return text + `. a line starts a stretch. to read one: {"pull":` +
		quoted(short(longest.Stored)) +
		`,"topic":1}; for more lines, a shorter "from" to "to"`
}
