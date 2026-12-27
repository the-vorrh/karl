package show

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dustin/go-humanize"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/serve"
)

// named is the columns a name has beside its numbers.
const named = 30

// weeks are one operation's two.
type weeks struct{ this, last measure.Stat }

// Stats writes how each operation went this week beside the last, its
// stages too if asked, and how much karl held at the end of each.
func Stats(w io.Writer, s serve.Stats, stages bool) error {
	var b strings.Builder
	all := paired(s)
	if !stages {
		maps.DeleteFunc(all, func(key [2]string, _ weeks) bool {
			return strings.Contains(key[0], "/")
		})
	}
	if len(all) == 0 {
		b.WriteString("nothing is measured yet\n")
	} else {
		fmt.Fprintf(&b, "%*s%24s%24s\n", named, "", "this week",
			"last week")
		fmt.Fprintf(&b, "%-*s%s%s\n", named, "operation",
			columns("calls", "middle", "slow"),
			columns("calls", "middle", "slow"))
	}
	for _, key := range slices.SortedFunc(maps.Keys(all), byName) {
		operation(&b, key, all[key])
	}
	sizes(&b, s.Size, s.Then)
	_, err := io.WriteString(w, b.String())
	return err
}

// byName orders operations by name and then tags.
func byName(a, b [2]string) int {
	return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
}

// paired puts the two weeks of each operation together.
func paired(s serve.Stats) map[[2]string]weeks {
	all := map[[2]string]weeks{}
	for _, stat := range s.This {
		all[[2]string{stat.Name, stat.Tags}] = weeks{this: stat}
	}
	for _, stat := range s.Last {
		key := [2]string{stat.Name, stat.Tags}
		both := all[key]
		both.last = stat
		all[key] = both
	}
	return all
}

// columns lays three values beside a name.
func columns(calls, middle, slow string) string {
	return fmt.Sprintf("%8s%8s%8s", calls, middle, slow)
}

// numbers are a week's calls and times, or dashes when it had none.
func numbers(s measure.Stat) string {
	if s.Calls == 0 {
		return columns("-", "-", "-")
	}
	calls := humanize.Comma(s.Calls)
	return columns(calls, took(s.Median), took(s.Slow))
}

// operation writes one, its tags and what else it counted beneath. A name
// too long for its column has a line to itself.
func operation(b *strings.Builder, key [2]string, w weeks) {
	name := key[0]
	if utf8.RuneCountInString(name) >= named {
		b.WriteString(name + "\n")
		name = ""
	}
	if w.this.Calls+w.last.Calls > 0 {
		fmt.Fprintf(b, "%-*s%s%s\n", named, name,
			numbers(w.this), numbers(w.last))
	} else if name != "" {
		b.WriteString(name + "\n")
	}
	var under []string
	if key[1] != "" {
		under = strings.Split(key[1], ",")
	}
	for _, count := range []string{"failed", "dropped"} {
		if n := w.this.Counts[count]; n > 0 {
			under = append(under, fmt.Sprintf("%s %d", count, n))
		}
	}
	if len(under) > 0 {
		wrap(b, "  ", "  ", strings.Join(under, " "))
	}
}

// sizes writes how much karl holds, now and a week ago.
func sizes(b *strings.Builder, now, then map[string]int64) {
	all := maps.Clone(now)
	if all == nil {
		all = map[string]int64{}
	}
	maps.Copy(all, then)
	if len(all) == 0 {
		return
	}
	const row = "%-44s%14s%14s\n"
	b.WriteString("\n" + fmt.Sprintf(row, "size", "now", "a week ago"))
	for _, what := range slices.Sorted(maps.Keys(all)) {
		fmt.Fprintf(b, row, what, size(now, what), size(then, what))
	}
}

// size writes one size, in bytes when that is what it counts.
func size(of map[string]int64, what string) string {
	n, ok := of[what]
	kind, _, _ := strings.Cut(what, ".")
	switch {
	case !ok:
		return "-"
	case kind == "bytes" || kind == "disk" || kind == "memory":
		return bytes(n)
	}
	return humanize.Comma(n)
}
