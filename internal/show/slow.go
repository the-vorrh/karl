package show

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/the-vorrh/karl/measure"
)

// Slow writes the slow ones, each with its stages, what it went through and
// what was asked.
func Slow(
	w io.Writer, all []measure.Story, hours int, zone *time.Location,
) error {
	var b strings.Builder
	for _, s := range all {
		story(&b, s, zone)
	}
	if len(all) == 0 {
		fmt.Fprintf(&b, "nothing slow in the last %d hours\n", hours)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// story writes one.
func story(b *strings.Builder, s measure.Story, zone *time.Location) {
	head := []string{s.At.In(zone).Format(stamp + ":05"), s.Name,
		took(s.Took)}
	if s.Failed {
		head = append(head, "failed")
	}
	for _, name := range slices.Sorted(maps.Keys(s.Tags)) {
		head = append(head, name+"="+s.Tags[name])
	}
	wrap(b, "", "    ", strings.Join(head, " "))
	listed(b, "stages", stages(s.Stages))
	var counts []string
	for _, name := range slices.Sorted(maps.Keys(s.Counts)) {
		n := s.Counts[name]
		counts = append(counts, fmt.Sprintf("%s %d", name, n))
	}
	listed(b, "went through", counts)
	for _, name := range slices.Sorted(maps.Keys(s.Notes)) {
		wrap(b, "  ", "    ", name+": "+s.Notes[name])
	}
}

// stages writes each stage with its time, and how often when more than
// once. Of a long story, as a pass that loaded much is, only the longest
// are written, in the order they came.
func stages(parts []measure.Part) []string {
	var all []string
	longest := longest(parts)
	for i, p := range parts {
		if !longest[i] {
			continue
		}
		text := p.Name + " " + took(p.Took)
		if p.Times > 1 {
			text += fmt.Sprintf(" x%d", p.Times)
		}
		all = append(all, text)
	}
	if more := len(parts) - len(all); more > 0 {
		all = append(all, fmt.Sprintf("and %d shorter", more))
	}
	return all
}

// longest says which parts are among the longest.
func longest(parts []measure.Part) map[int]bool {
	order := make([]int, len(parts))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(parts[b].Took, parts[a].Took)
	})
	among := map[int]bool{}
	for _, i := range order[:min(len(order), mostStages)] {
		among[i] = true
	}
	return among
}

// listed writes a labelled list, when it has anything in it.
func listed(b *strings.Builder, label string, all []string) {
	if len(all) > 0 {
		wrap(b, "  ", "    ", label+": "+strings.Join(all, ", "))
	}
}
