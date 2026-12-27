package tool

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/store"
)

const (
	// filed is the most calls a file answer lists.
	filed = 6
	// toolsMost holds the line that counts calls by tool.
	toolsMost = 150
	// toolNameMost holds a tool's name that is to be sent back.
	toolNameMost = 48
	// formsShown is the most ways of writing a path that are offered.
	formsShown = 2
)

// file lists the calls that acted on a path, newest first, and with all
// those that only mention it too. A subagent's are among them, since what
// it did was done.
func (q *question) file(ctx context.Context) (string, error) {
	span := q.span
	span.Subs = true
	asked := recall.Asked{
		Path: q.req.File, Tool: q.req.Tool, Mentions: q.req.All}
	got, err := q.karl.Recall.Naming(ctx, asked, span, filed)
	if err != nil {
		return "", err
	}
	unread, err := q.unreadable(ctx, span)
	if err != nil {
		return "", err
	}
	if got.Total == 0 {
		// What was unreadable bears on none only when asked narrowly.
		if !q.narrowed() {
			unread.parts = 0
		}
		return q.unnamed(got, unread), nil
	}
	p := sheet{head: q.headed(got), tail: q.short(got, unread)}
	for _, call := range got.Calls {
		p.lines = append(p.lines, q.called(call))
	}
	if got.Total > len(got.Calls) {
		p.spare = q.narrowings(got.Tally, got.Total)
	}
	return p.render(), nil
}

// called is the line of a call.
func (q *question) called(call recall.Call) entry {
	base := []string{strings.ToLower(path.Base(q.req.File))}
	e := q.entryOf(call.Stored, base)
	if call.Mention {
		e.note, e.brief = " (mentions it)", " (mention)"
	}
	return e
}

// calls says how many calls, by the tool asked for, there are of the path:
// on it, or, with those that only mention it, naming it.
func (q *question) calls(n int) string {
	of, to := "call", " on "
	if q.req.Tool != "" {
		of = label(q.req.Tool, toolMost) + " call"
	}
	if q.req.All {
		to = " naming "
	}
	if n == 0 {
		return "no " + of + to + label(q.req.File, 40)
	}
	return plural(n, of, of+"s") + to + label(q.req.File, 60)
}

// mentioning says how many calls only mention the path, and, when they are
// not listed, how to have them.
func (q *question) mentioning(n int) []string {
	only := " only mentions it"
	if n != 1 {
		only = " only mention it"
	}
	switch {
	case n == 0:
		return nil
	case q.req.All:
		return []string{fmt.Sprintf("%d of them%s", n, only)}
	}
	return []string{fmt.Sprintf(`%d more%s: add "all":true`, n, only)}
}

// headed is what comes before the calls: how many, by which tools, how
// many were placed by where they ran, and how many only mention it.
func (q *question) headed(got recall.Naming) []string {
	head := []string{q.calls(got.Total) + ", newest first:"}
	if len(got.Tools) > 1 {
		head = append(head, byTool(got.Tools)+` (add "tool")`)
	}
	if got.Placed > 0 {
		head = append(head, fmt.Sprintf(
			"%d wrote it in part, placed by their directory",
			got.Placed))
	}
	return append(head, q.mentioning(got.Mentions)...)
}

// byTool counts the calls of each tool, whole names to be sent back.
func byTool(tools []store.Count) string {
	line, sep := "by tool:", " "
	for i, c := range tools {
		one := fmt.Sprintf("%s%s %d",
			sep, label(c.Value, toolNameMost), c.N)
		if i > 0 && len(line)+len(one) > toolsMost {
			return line + fmt.Sprintf(", %d more", len(tools)-i)
		}
		line, sep = line+one, ", "
	}
	return line
}

// perhaps says how to ask for the calls that may mean the path.
func perhaps(forms []store.Count) []string {
	if len(forms) == 0 {
		return nil
	}
	var shown []string
	for _, c := range forms[:min(len(forms), formsShown)] {
		written := label(strings.TrimLeft(c.Value, "~./"), 40)
		shown = append(shown,
			fmt.Sprintf(`{"file":%s} %d`, quoted(written), c.N))
	}
	return []string{"may be it too, directory unknown: " +
		strings.Join(shown, " ")}
}

// unreadableParts counts what could not be read.
func unreadableParts(n int) string {
	return plural(n, "unreadable part", "unreadable parts")
}

// short says what keeps a list of calls from being all there were.
func (q *question) short(got recall.Naming, hidden unread) []string {
	lines := append(warned(got.Rereading), perhaps(got.Unsure)...)
	if got.Undated > 0 {
		lines = append(lines, plural(got.Undated, "undated call",
			"undated calls")+" left out by from/to")
	}
	lines = append(lines, leftOut(got.Lookups)...)
	if got.Damaged > 0 {
		lines = append(lines, plural(got.Damaged,
			"damaged event was", "damaged events were")+" not read")
	}
	if got.Behind {
		lines = append(lines,
			"karl is behind: the newest calls may be missing")
	}
	if q.req.All && hidden.parts > 0 {
		lines = append(lines, unreadableParts(hidden.parts)+
			" elsewhere "+strings.Join(hidden.cites, " "))
	}
	return lines
}

// unnamed answers that there was no such call, as far as can be told. What
// else there is to say is given as long as there is room, how to ask first.
func (q *question) unnamed(got recall.Naming, hidden unread) string {
	lines := append(q.mentioning(got.Mentions), perhaps(got.Unsure)...)
	lines = append(lines, leftOut(got.Lookups)...)
	if got.Behind {
		lines = append(lines, "karl is behind")
	}
	if got.Undated > 0 {
		lines = append(lines, fmt.Sprintf(
			"%d undated left out", got.Undated))
	}
	if len(got.Tools) > 0 {
		lines = append(lines, byTool(got.Tools))
	}
	return terse(q.calls(0), hidden.brief(got.Damaged), got.Rereading,
		lines)
}

// lostIn takes the count of damaged events out of an error from the store.
func lostIn(err error) (int, error) {
	var damage *store.Damage
	if errors.As(err, &damage) {
		return len(damage.IDs), nil
	}
	return 0, err
}
