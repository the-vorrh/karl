package tool

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// whoMost is the most parties one request can name.
const whoMost = 20

// question is a request that has been read.
type question struct {
	// karl answers it.
	karl Karl
	// req is as it was asked, its words trimmed.
	req Request
	// span is who and when it means.
	span stream.Span
	// zone is where its times are.
	zone *time.Location
	// receipt is for the mail given, or empty.
	receipt string
}

// layout is a way a time can be written, and how long what it names is.
type layout struct {
	// form is as the time package reads it.
	form string
	// years, months and days are its length, all zero for an instant.
	years, months, days int
}

// layouts are the ways a time can be written.
var layouts = []layout{
	{time.RFC3339, 0, 0, 0},
	{"2006-01-02T15:04Z07:00", 0, 0, 0},
	{"2006-01-02T15:04:05", 0, 0, 0},
	{"2006-01-02T15:04", 0, 0, 0},
	{"2006-01-02 15:04", 0, 0, 0},
	{"2006-01-02", 0, 0, 1},
	{"2006-01", 0, 1, 0},
	{"2006", 1, 0, 0},
}

// read checks a request and works out what it means.
func read(ctx context.Context, karl Karl, req Request) (*question, error) {
	req.Find = strings.TrimSpace(req.Find)
	req.File = strings.TrimSpace(req.File)
	req.Tool = strings.TrimSpace(req.Tool)
	req.Mail = strings.TrimSpace(req.Mail)
	q := &question{karl: karl, req: req, zone: cmp.Or(karl.Zone, time.UTC)}
	if err := check(req); err != nil {
		return nil, err
	}
	if err := q.when(); err != nil {
		return nil, err
	}
	if err := q.whose(ctx); err != nil {
		return nil, err
	}
	q.span.Subs, q.span.Lookups = req.All, req.Lookups
	return q, q.parties(ctx)
}

// check refuses fields that cannot go together.
func check(req Request) error {
	spanned := len(req.Who) > 0 || req.From != "" || req.To != ""
	switch {
	case req.Mail != "" && (len(req.Who) > 0 || req.Find != "" ||
		req.Pull != "" || req.File != "" || req.By != ""):
		return refuse("mail goes alone, or with from and to")
	case req.Around < 0:
		return refuse("around cannot be negative")
	case req.Topic < 0:
		return refuse("topic is 1, or more for wider")
	case req.Topic > 0 && (req.Pull == "" || req.Around > 0):
		const say = `topic goes with pull alone: ` +
			`{"pull":"#…","topic":1}`
		return refuse(say)
	case req.Pull != "" &&
		(spanned || req.Find != "" || req.File != "" || req.By != ""):
		return refuse("pull goes alone, or with around or topic")
	case req.Pull == "" && req.Around != 0:
		return refuse(`around goes with pull: {"pull":"#…","around":3}`)
	case req.File != "" && (req.Find != "" || req.By != ""):
		return refuse("file goes with who, from, to, tool and all only")
	case req.File == "" && req.Tool != "":
		const say = `tool goes with file: ` +
			`{"file":"go.mod","tool":"Edit"}`
		return refuse(say)
	case req.Pull == "" && req.File == "" && req.Find == "" && !spanned &&
		req.Mail == "":
		const say = `say find, who, from, to, pull or file: ` +
			`{"find":"words"}`
		return refuse(say)
	}
	return nil
}

// when reads from and to.
func (q *question) when() error {
	var err error
	if q.span.From, err = q.moment(q.req.From, false); err != nil {
		return err
	}
	if q.span.To, err = q.moment(q.req.To, true); err != nil {
		return err
	}
	from, to := q.span.From, q.span.To
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return refuse("to is not after from")
	}
	return nil
}

// timed reports whether the request asked for a time.
func (q *question) timed() bool {
	return !q.span.From.IsZero() || !q.span.To.IsZero()
}

// moment reads one time. As an end, a day, month or year runs to the
// start of the next.
func (q *question) moment(text string, end bool) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	for _, l := range layouts {
		at, err := time.ParseInLocation(l.form, text, q.zone)
		if err != nil || at.Year() < 2 {
			continue
		}
		if end {
			at = at.AddDate(l.years, l.months, l.days)
		}
		return at, nil
	}
	return time.Time{}, refuse(
		"bad time %q: use 2024-03-05, 2024-03, 2024 or "+
			"2024-03-05T14:00", label(text, 40))
}

// parties turns who was asked for into names and sessions. A name karl
// does not know is refused, with those it does that are closest.
func (q *question) parties(ctx context.Context) error {
	if len(q.req.Who) == 0 {
		return nil
	}
	if len(q.req.Who) > whoMost {
		return refuse("who takes at most %d", whoMost)
	}
	named, err := q.karl.Store.Names(ctx)
	if err != nil {
		return err
	}
	names := nameList(named)
	for _, asked := range q.req.Who {
		if q.isPerson(asked) {
			if err := q.asPerson(asked, names); err != nil {
				return err
			}
			continue
		}
		who, err := q.party(ctx, asked, names)
		if err != nil {
			return err
		}
		q.span.Who = append(q.span.Who, who)
	}
	return nil
}

// nameList is the names alone.
func nameList(named []store.Named) []string {
	names := make([]string, len(named))
	for i, n := range named {
		names[i] = n.Name
	}
	return names
}

// party reads one of who: a name, or else a session by its id. An id that
// means no session is refused, so that it is never answered "none".
func (q *question) party(
	ctx context.Context, asked string, names []string,
) (stream.Who, error) {
	if name, ok := calls(asked, names); ok {
		return stream.Who{Name: name}, nil
	}
	key, err := q.identified(ctx, asked)
	if err == nil && key == "" {
		err = unknown(asked, names)
	}
	return stream.Who{Session: key}, err
}

// calls is the name asked for. One in the wrong case is taken when only one
// name can be meant.
func calls(asked string, names []string) (string, bool) {
	if slices.Contains(names, asked) {
		return asked, true
	}
	alike := slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return !strings.EqualFold(n, asked)
	})
	if len(alike) == 1 {
		return alike[0], true
	}
	return "", false
}

// identified is the key of the one session an id means, or empty when it
// means none. One that means several is refused, naming a few.
func (q *question) identified(
	ctx context.Context, asked string,
) (string, error) {
	got, err := q.karl.Store.Identify(ctx, asked)
	if err != nil || len(got) == 0 {
		return "", err
	}
	if len(got) == 1 {
		return got[0].Key, nil
	}
	return "", refuse("more than one session is %q, so ask for one: %s",
		label(asked, 40), strings.Join(store.Apart(got), ", "))
}

// unknown says a name or an id is not known, and which three names are
// closest.
func unknown(asked string, names []string) error {
	if len(names) == 0 {
		return refuse("no name or session %q: karl knows no names",
			label(asked, 40))
	}
	far := func(name string) int {
		return distance(strings.ToLower(asked), strings.ToLower(name))
	}
	near := slices.SortedFunc(slices.Values(names), func(a, b string) int {
		return cmp.Or(far(a)-far(b), strings.Compare(a, b))
	})
	var shown []string
	for _, name := range near[:min(3, len(near))] {
		shown = append(shown, label(name, 30))
	}
	return refuse("no name or session %q. closest names: %s",
		label(asked, 40), strings.Join(shown, ", "))
}

// distance is how many letters must be put in, taken out or changed to
// turn one name into another. Long names are compared by their starts.
func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	x, y = x[:min(len(x), 40)], y[:min(len(y), 40)]
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := range x {
		diagonal := row[0]
		row[0] = i + 1
		for j := range y {
			changed := diagonal
			if x[i] != y[j] {
				changed++
			}
			diagonal = row[j+1]
			row[j+1] = min(changed, row[j]+1, diagonal+1)
		}
	}
	return row[len(y)]
}

// Before reports whether a request asks only of what was before a time, by
// a clock in zone.
func (r Request) Before(at time.Time, zone *time.Location) bool {
	q := question{req: r, zone: cmp.Or(zone, time.UTC)}
	return q.when() == nil && !q.span.To.IsZero() && !q.span.To.After(at)
}
