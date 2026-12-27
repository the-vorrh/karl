package tool

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

const (
	// listed is the most lines given when that is all there is.
	listed = 5
	// best is how many are given when there are more.
	best = 3
	// offered is the most narrowings of one sort.
	offered = 3
	// offerMost is the longest narrowing worth offering, as written.
	offerMost = 60
	// wordsMost is the most missing words named.
	wordsMost = 6
)

// plural writes a count with its word.
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// everyKind is every kind of event, for a latest that leaves nothing out.
func everyKind() []stream.Kind {
	kinds := []stream.Kind{stream.Call, stream.Result, stream.Boundary,
		stream.Finding, stream.Record, stream.Name, stream.Refusal,
		stream.Usage}
	for _, n := range slices.Sorted(maps.Keys(vulturev1.TurnKind_name)) {
		kinds = append(kinds, stream.Turn(vulturev1.TurnKind(n)))
	}
	return kinds
}

// find gives the moments that match, or the latest when there are no
// words.
func (q *question) find(ctx context.Context) (string, error) {
	if q.req.told() {
		text, err := q.over(ctx)
		if text != "" || err != nil {
			return text, err
		}
	}
	span := q.span
	if q.req.Find == "" && q.req.All {
		span.Kinds = everyKind()
	}
	got, err := q.karl.Recall.Find(ctx, q.req.Find, span, listed)
	if err != nil {
		return "", err
	}
	if len(got.Found) == 0 {
		return q.nothing(ctx, got)
	}
	return q.listing(ctx, got)
}

// listing writes what was found: all of it, or the best and how to narrow.
func (q *question) listing(
	ctx context.Context, got recall.Answer,
) (string, error) {
	// Recall tallies only when what it gave is not all there is.
	more := len(got.Tally.Months) > 0
	shown := got.Found
	if more {
		shown = shown[:min(best, len(shown))]
	}
	head, lacks := missing(shown, got.Absent)
	out := append(warned(got.Rereading), helpers(got.Helpers)...)
	out = append(out, q.unsigned(got.Unsigned)...)
	p := sheet{head: append(q.meant(), head...),
		tail: append(append(out, leftOut(got.Lookups)...),
			unsearched(got.Damaged)...)}
	for i, f := range shown {
		e := q.entryOf(f.Stored, f.Matched)
		full, brief := q.copies(f)
		e.note = lacks[i] + here(f) + full
		e.brief = briefly(lacks[i]) + here(f) + brief
		p.lines = append(p.lines, e)
	}
	if more {
		p.spare = q.offers(got)
	}
	left, err := q.left(ctx)
	p.tail = append(p.tail, left...)
	return p.render(), err
}

// briefly says that a line lacks something without saying what.
func briefly(lacks string) string {
	if lacks == "" {
		return ""
	}
	return " (lacks some)"
}

// here says how many matching events a line stands for in its own moment.
func here(f recall.Found) string {
	if f.Matches < 2 {
		return ""
	}
	return fmt.Sprintf(" [%d matching here]", f.Matches)
}

// missing sorts the words lines lack. Those no line shown has are said
// once, and those another shown line has are said on the lines without.
func missing(
	shown []recall.Found, absent []string,
) (head []string, lines []string) {
	lacking := map[string]int{}
	for _, f := range shown {
		for _, word := range f.Lacks {
			lacking[word]++
		}
	}
	lines = make([]string, len(shown))
	var none []string
	for i, f := range shown {
		var own []string
		for _, word := range f.Lacks {
			switch {
			case lacking[word] < len(shown):
				own = append(own, word)
			case i == 0 && !slices.Contains(absent, word):
				none = append(none, word)
			}
		}
		lines[i] = named(" (lacks ", own, ")")
	}
	return overall(none, absent), lines
}

// overall is the line about words that no line shown has.
func overall(none, absent []string) []string {
	text := strings.Join(slices.DeleteFunc([]string{
		named("no line here has: ", none, ""),
		named("nowhere: ", absent, ""),
	}, func(part string) bool { return part == "" }), "; ")
	if text == "" {
		return nil
	}
	return []string{text}
}

// named lists words between a start and an end, or is empty without any.
func named(start string, words []string, end string) string {
	if len(words) == 0 {
		return ""
	}
	var shown []string
	for _, w := range words[:min(len(words), wordsMost)] {
		shown = append(shown, label(w, 20))
	}
	if len(words) > wordsMost {
		shown = append(shown, "…")
	}
	return start + strings.Join(shown, ", ") + end
}

// unsearched says, of a find, that damaged events were passed over.
func unsearched(n int) []string {
	if n == 0 {
		return nil
	}
	return []string{plural(n, "damaged event was", "damaged events were") +
		" not searched"}
}

// damaged says that something could not be read, when that is so.
func damaged(n int) []string {
	if n == 0 {
		return nil
	}
	return []string{plural(n, "event", "events") +
		" unreadable: this may be incomplete"}
}

// offers says how many there are and how to narrow them.
func (q *question) offers(got recall.Answer) []string {
	count := plural(got.Total, "event", "events")
	if q.req.Find != "" {
		count = plural(got.Moments, "moment", "moments") + ", " + count
	}
	out := []string{count + ". narrow with:"}
	narrow := q.narrowings(got.Tally, got.Total)
	if len(narrow) == 0 {
		const otherwise = `a rarer word, "by", or days in "from"`
		narrow = []string{otherwise}
	}
	return append(out, narrow...)
}

// narrowings writes those that would divide a total, each as the fields to
// send.
func (q *question) narrowings(tally store.Tally, total int) []string {
	var out []string
	divides := func(c store.Count) bool {
		return c.Value != "" && c.N > 0 && c.N < total &&
			len(quoted(c.Value)) <= offerMost
	}
	for _, c := range first(tally.Who, divides) {
		offer := fmt.Sprintf(`{"who":[%s]} %d`, quoted(c.Value), c.N)
		out = append(out, offer)
	}
	// Months are counted in UTC, so elsewhere their edges are not exact.
	about := ""
	if q.zone != time.UTC {
		about = "~"
	}
	for _, c := range first(tally.Months, divides) {
		month := quoted(c.Value)
		out = append(out, fmt.Sprintf(`{"from":%s,"to":%s} %s%d`,
			month, month, about, c.N))
	}
	return out
}

// first gives the largest few counts that pass.
func first(counts []store.Count, pass func(store.Count) bool) []store.Count {
	fails := func(c store.Count) bool { return !pass(c) }
	kept := slices.DeleteFunc(slices.Clone(counts), fails)
	return kept[:min(offered, len(kept))]
}
