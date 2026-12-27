package show

import (
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/the-vorrh/karl/journal"
)

// sessionShown is how much of a session's id is written.
const sessionShown = 8

// Journal writes what karl was asked and what it said of itself, each with
// the answer whole when answers are wanted.
func Journal(
	w io.Writer, all []journal.Entry, hours int, answers bool,
	zone *time.Location,
) error {
	var b strings.Builder
	for _, e := range all {
		if e.Question() {
			question(&b, e, answers, zone)
			continue
		}
		wrap(&b, "", "    ", strings.Join(append([]string{
			at(e, zone), "karl:", e.Message}, rest(e)...), " "))
	}
	if len(all) == 0 {
		fmt.Fprintf(&b, "nothing written in the last %d hours\n", hours)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// at is when an entry was written.
func at(e journal.Entry, zone *time.Location) string {
	if e.At.IsZero() {
		return "undated"
	}
	return e.At.In(zone).Format(stamp + ":05")
}

// rest is what else an entry holds, by name.
func rest(e journal.Entry) []string {
	var all []string
	for _, name := range slices.Sorted(maps.Keys(e.Rest)) {
		all = append(all, fmt.Sprintf("%s=%v", name, e.Rest[name]))
	}
	return all
}

// question writes one, in two lines or with its whole answer.
func question(
	b *strings.Builder, e journal.Entry, answers bool, zone *time.Location,
) {
	head := []string{at(e, zone)}
	if e.Home != "" {
		head = append(head, filepath.Base(e.Home))
	}
	if e.Session != "" {
		id := e.Session
		head = append(head, id[:min(len(id), sessionShown)])
	}
	head = append(head, e.Harness)
	wrap(b, "", "    ", plainly(strings.Join(head, " ")))
	wrap(b, "  asked ", "    ", plainly(string(e.Request)))
	ms := time.Duration(e.Took * float64(time.Millisecond))
	switch {
	case e.Reason != "":
		wrap(b, "  refused ", "    ", plainly(e.Reason))
	case answers:
		fmt.Fprintf(b, "  given in %s\n", took(ms))
		for line := range strings.SplitSeq(e.Answer, "\n") {
			b.WriteString("  | " + plainly(line) + "\n")
		}
	default:
		first, _, _ := strings.Cut(e.Answer, "\n")
		text := fmt.Sprintf("%d lines, %s, in %s: %s",
			strings.Count(e.Answer, "\n")+1,
			bytes(int64(len(e.Answer))), took(ms), plainly(first))
		wrap(b, "  given ", "    ", text)
	}
}

// plainly takes out what a terminal would obey.
func plainly(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}
