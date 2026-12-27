// Package show writes what karl says of itself as plain text that fits a
// terminal: its state, what was slow, and this week beside the last.
package show

import (
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dustin/go-humanize"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/sentinel"
	"github.com/the-vorrh/karl/serve"
)

const (
	// width is the most columns a line takes.
	width = 78
	// mostFailures is how many sources that failed are listed.
	mostFailures = 10
	// mostSaid is how many lines of each sort the sentinels get.
	mostSaid = 40
	// mostKept is how many of what was not kept are listed: more, since a
	// loss of karl's own making may be any one of them.
	mostKept = 200
	// mostStages is how many stages of one slow story are written.
	mostStages = 12
	// stamp is how a time is written.
	stamp = "01-02 15:04"
)

// State writes what karl is doing and how far behind it is.
func State(w io.Writer, s serve.Status, zone *time.Location) error {
	var b strings.Builder
	line(&b, "doing", s.Doing)
	current := "not yet"
	if !s.Current.IsZero() {
		current = s.Current.In(zone).Format(stamp)
	}
	line(&b, "up to date at", current)
	if s.Behind {
		line(&b, "behind", s.Why)
	}
	line(&b, "read", fmt.Sprintf("%d sources since it started", s.Read))
	for _, t := range s.Trouble {
		line(&b, "trouble", t)
	}
	sentinels(&b, s.Sentinels)
	line(&b, "search index", bytes(s.IndexBytes))
	line(&b, "free disk", fmt.Sprintf("%s (collects above %s)",
		bytes(signed(s.FreeBytes)), bytes(signed(s.MinFree))))
	failures(&b, s.Failures)
	_, err := io.WriteString(w, b.String())
	return err
}

// signed is a size as a signed number, held to the largest of those.
func signed(n uint64) int64 { return int64(min(n, math.MaxInt64)) }

// sentinels lists what is missing, what is lost and not yet known, what is
// new, and then the counts of what is lost and known of.
func sentinels(b *strings.Builder, r sentinel.Report) {
	for _, each := range []struct {
		label string
		all   []string
		most  int
	}{{"missing", r.Faults, mostSaid}, {"alarm", r.Alarms, mostSaid},
		{"new", r.News, mostSaid}, {"not kept", r.Losses, mostKept}} {
		for _, said := range each.all[:min(len(each.all), each.most)] {
			line(b, each.label, said)
		}
		if more := len(each.all) - each.most; more > 0 {
			fmt.Fprintf(b, "  and %d more %s\n", more, each.label)
		}
	}
}

// failures lists the first of the sources that could not be read.
func failures(b *strings.Builder, all []serve.Failure) {
	if len(all) == 0 {
		return
	}
	line(b, "failed", fmt.Sprintf("%d sources", len(all)))
	for _, f := range all[:min(len(all), mostFailures)] {
		wrap(b, "  ", "    ", f.Origin+": "+f.Reason)
	}
	if more := len(all) - mostFailures; more > 0 {
		fmt.Fprintf(b, "  and %d more\n", more)
	}
}

// line writes a label and what it is of.
func line(b *strings.Builder, label, text string) {
	wrap(b, "", "  ", label+": "+text)
}

// wrap writes text in lines of at most width, breaking at spaces where
// there are any, the first after first and the rest after next.
func wrap(b *strings.Builder, first, next, text string) {
	text = strings.Join(strings.Fields(text), " ")
	indent := first
	for utf8.RuneCountInString(indent+text) > width {
		room := width - len(indent)
		cut := len(string([]rune(text)[:room+1]))
		if at := strings.LastIndexByte(text[:cut], ' '); at > 0 {
			cut = at
		} else {
			cut = len(string([]rune(text)[:room]))
		}
		b.WriteString(indent + text[:cut] + "\n")
		text = strings.TrimPrefix(text[cut:], " ")
		indent = next
	}
	b.WriteString(indent + text + "\n")
}

// bytes writes a number of bytes.
func bytes(n int64) string { return humanize.Bytes(uint64(max(n, 0))) }

// took writes a time in as few characters as say it.
func took(d time.Duration) string {
	// What fell past the last bucket has no upper edge to tell.
	last := measure.Buckets[len(measure.Buckets)-1]
	switch {
	case d > last:
		return fmt.Sprintf("over %dh", int(last.Hours()))
	case d < time.Millisecond:
		return fmt.Sprintf("%dµs", d.Microseconds())
	case d < time.Second:
		return short(float64(d)/float64(time.Millisecond)) + "ms"
	case d < time.Minute:
		return short(d.Seconds()) + "s"
	}
	return d.Round(time.Second).String()
}

// short writes a number to one place, or none when that is a nought.
func short(n float64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", n), ".0")
}
