package tool

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// nothing says that there is none, and, when a time was asked for, where
// the nearest are. What was not searched goes on the same line, and what
// might be asked instead after it.
func (q *question) nothing(
	ctx context.Context, found recall.Answer,
) (string, error) {
	text, err := "none", error(nil)
	switch {
	case !q.timed():
	case q.req.Find != "" || len(q.span.Said) > 0:
		text, err = q.months(ctx)
	default:
		text, err = q.dates(ctx)
	}
	if err != nil {
		return "", err
	}
	got, err := q.account(ctx)
	if err != nil {
		return "", err
	}
	more := append(helpers(found.Helpers), q.unsigned(found.Unsigned)...)
	more = append(more, leftOut(found.Lookups)...)
	return terse(text, got.brief(found.Damaged), found.Rereading,
		append(more, q.meant()...)), nil
}

// months says which months near the time asked for have a match.
func (q *question) months(ctx context.Context) (string, error) {
	span := q.span
	span.From, span.To = time.Time{}, time.Time{}
	// With no lines wanted, all recall does is count.
	got, err := q.karl.Recall.Find(ctx, q.req.Find, span, 0)
	if err != nil {
		return "", err
	}
	var have []string
	for _, c := range got.Tally.Months {
		if c.Value != "" && c.N > 0 {
			have = append(have, label(c.Value, len("2006-01")))
		}
	}
	slices.Sort(have)
	if len(have) == 0 {
		return "none", nil
	}
	return "none then. matches in " +
		strings.Join(q.beside(have), ", "), nil
}

// beside picks, of sorted months, the last up to the time asked for and
// the first from its end.
func (q *question) beside(have []string) []string {
	month := func(at time.Time) string { return at.UTC().Format("2006-01") }
	var picked []string
	if !q.span.From.IsZero() {
		i, found := slices.BinarySearch(have, month(q.span.From))
		if found {
			i++
		}
		if i > 0 {
			picked = append(picked, have[i-1])
		}
	}
	if !q.span.To.IsZero() {
		i, _ := slices.BinarySearch(have, month(q.span.To.Add(-1)))
		if i < len(have) && !slices.Contains(picked, have[i]) {
			picked = append(picked, have[i])
		}
	}
	if len(picked) == 0 {
		picked = have[len(have)-1:]
	}
	return picked
}

// dates says the nearest days with anything, either side of the time.
func (q *question) dates(ctx context.Context) (string, error) {
	var near []string
	if !q.span.From.IsZero() {
		before, _, err := q.karl.Store.Nearest(ctx, q.span.From, q.span)
		if err != nil {
			return "", err
		}
		if before != nil {
			near = append(near, q.day(before.Time)+" before")
		}
	}
	if !q.span.To.IsZero() {
		_, after, err := q.karl.Store.Nearest(ctx, q.span.To, q.span)
		if err != nil {
			return "", err
		}
		if after != nil {
			near = append(near, q.day(after.Time)+" after")
		}
	}
	if len(near) == 0 {
		return "none", nil
	}
	return "none then. nearest: " + strings.Join(near, ", "), nil
}

// unread is what karl does not have of a span.
type unread struct {
	// parts counts what could not be read, and cites some of it.
	parts int
	cites []string
	// undated counts events a time span leaves out for having no time.
	undated int
}

// brief says at the end of a short line what was not searched, with how
// many events were damaged.
func (u unread) brief(damaged int) string {
	var parts []string
	for _, c := range []struct {
		n    int
		word string
	}{{damaged, "damaged"}, {u.parts, "unreadable"},
		{u.undated, "undated"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c.n, c.word))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "; skipped " + strings.Join(parts, ", ")
}

// unreadable counts what could not be read of a span.
func (q *question) unreadable(
	ctx context.Context, span stream.Span,
) (unread, error) {
	span.Kinds, span.Roles = nil, nil
	gaps, err := q.karl.Recall.Unreadable(ctx, span)
	u := unread{parts: gaps.N}
	for _, ref := range gaps.Refs {
		u.cites = append(u.cites, short(store.Stored{Ref: ref}))
	}
	return u, err
}

// narrowed reports whether only some party or time was asked of. What could
// not be read bears on an answer of nothing only then: of everything there
// is always something.
func (q *question) narrowed() bool {
	return len(q.span.Who) > 0 || q.timed()
}

// account works out, for an answer of nothing with all asked for, what of
// those asked of karl does not have.
func (q *question) account(ctx context.Context) (unread, error) {
	var u unread
	var err error
	if !q.req.All || !q.narrowed() {
		return u, nil
	}
	u, err = q.unreadable(ctx, q.span)
	if err != nil || !q.timed() {
		return u, err
	}
	u.undated, err = q.undated(ctx)
	return u, err
}

// left says, beside lines that were found, how many events a time leaves
// out for having none, when all was asked for. What could not be read is
// not said there: it casts no doubt on the lines.
func (q *question) left(ctx context.Context) ([]string, error) {
	if !q.req.All || !q.timed() {
		return nil, nil
	}
	n, err := q.undated(ctx)
	if n == 0 {
		return nil, err
	}
	return []string{fmt.Sprintf("%d undated left out", n)}, err
}

// undated counts the events a time span leaves out for having no time.
func (q *question) undated(ctx context.Context) (int, error) {
	_, tally, err := q.karl.Store.Latest(ctx, q.span, 0)
	_, err = lostIn(err)
	return tally.Undated, err
}
