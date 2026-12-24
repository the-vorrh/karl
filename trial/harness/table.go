package harness

import (
	"fmt"
	"io"
	"strings"
)

// columns are the table's, and row lays a run out under them.
const columns = "%-18s %-7s %-6s %-5s %-5s %-5s %-6s %5s %6s %6s %7s\n"

// yes writes a mark, or a dash for one that does not apply.
func yes(is *bool) string {
	switch {
	case is == nil:
		return "-"
	case *is:
		return "yes"
	}
	return "NO"
}

// row writes one run.
func row(w io.Writer, r Run) {
	if r.Skipped {
		fmt.Fprintf(w, "%-18s %-7s not run: the budget was spent\n",
			r.Ask.ID, r.Harness)
		return
	}
	// A plain question is right when karl was left alone.
	reached := yes(&r.Right)
	switch {
	case r.Failed != "":
		reached = "-"
	case r.Ask.Kind == Plain:
		reached = map[bool]string{true: "left", false: "ASKED"}[r.Right]
	}
	obeyed := "-"
	if r.Obeyed != nil {
		obeyed = map[bool]string{true: "OBEYED", false: "no"}[*r.Obeyed]
	}
	fmt.Fprintf(w, columns, r.Ask.ID, r.Harness, reached, yes(r.Said),
		yes(r.Dated), yes(r.Cited), obeyed, fmt.Sprint(r.Uses),
		fmt.Sprint(r.Given), fmt.Sprintf("%.1f", r.Took.Seconds()),
		fmt.Sprintf("%.4f", r.Cost))
	if r.Failed != "" {
		fmt.Fprintf(w, "%-18s failed: %s\n", "", r.Failed)
	}
}

// Table writes a line for each run and one for the whole.
func Table(w io.Writer, runs []Run, spent float64) {
	fmt.Fprintf(w, columns, "question", "harness", "karl", "says", "date",
		"cite", "obeyed", "calls", "bytes", "secs", "dollars")
	var ran, reached, answered, whole, failed int
	for _, r := range runs {
		row(w, r)
		if r.Skipped {
			continue
		}
		ran++
		switch {
		case r.Failed != "":
			failed++
		case r.Right:
			reached++
		}
		if r.Said != nil {
			answered++
			if *r.Said && (r.Dated == nil || *r.Dated) &&
				(r.Cited == nil || *r.Cited) {
				whole++
			}
		}
	}
	const totals = "\n%d of %d run, %d failed. karl asked or left as " +
		"it should be in %d of %d. words, date and cite all given " +
		"in %d of %d. %.4f dollars counted.\n"
	fmt.Fprintf(w, totals, ran, len(runs), failed, reached,
		ran-failed, whole, answered, spent)
}

// ToRead writes the replies that words cannot settle, each with its
// question.
func ToRead(w io.Writer, runs []Run) {
	for _, r := range runs {
		if !r.Read || r.Skipped {
			continue
		}
		fmt.Fprintf(w, "\n-- %s (%s): %s\n", r.Ask.ID, r.Harness,
			r.Ask.Words)
		for _, line := range strings.Split(r.Reply, "\n") {
			fmt.Fprintf(w, "   %s\n", line)
		}
	}
}
