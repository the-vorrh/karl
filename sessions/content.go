package sessions

// What an event says, for its key. Only what was said or done goes in, and
// each such field is named here and nowhere else. A field a later vulture
// fills is not among them, so it renames nothing already stored.
//
// Changing this list, or how it is spelled, changes keys, and a changed key
// stores all history a second time.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// content is a digest of what an event says was said or done.
func content(of *vulturev1.Event) string {
	return digest(spell(said(of)))
}

// said is the values of an event's fields that go into its key. A boundary
// has none: it says no more than its record does.
func said(of *vulturev1.Event) []string {
	switch {
	case of.HasTurn():
		return turnSaid(of.GetTurn())
	case of.HasCall():
		return []string{of.GetCall().GetTool(), of.GetCall().GetInput()}
	case of.HasResult():
		return []string{of.GetResult().GetContent()}
	case of.HasName():
		return []string{number(of.GetName().GetKind()),
			of.GetName().GetText()}
	case of.HasRefusal():
		return []string{of.GetRefusal().GetCode()}
	case of.HasFinding():
		return []string{number(of.GetFinding().GetKind()),
			of.GetFinding().GetField()}
	case of.HasRecord():
		return ranIn(of.GetRecord())
	}
	return nil
}

// turnSaid is a turn's texts and thinking. How many texts there are comes
// first, so that a text is never taken for a thought of the same words.
func turnSaid(turn *vulturev1.Turn) []string {
	texts := []string{strconv.Itoa(len(turn.GetTexts()))}
	return slices.Concat(texts, turn.GetTexts(), turn.GetThinking())
}

// ranIn is where a record says the session ran, and whether it was taken
// back.
func ranIn(record *vulturev1.Record) []string {
	return []string{record.GetCwd(), record.GetGitBranch(),
		record.GetVersion(), number(record.GetWithdrawn())}
}

// number spells an enum by its number, which outlasts any renaming.
func number[E ~int32](value E) string {
	return strconv.Itoa(int(value))
}

// spell writes values each after its length, so that no two lists of them
// are written alike.
func spell(values []string) string {
	var out strings.Builder
	for _, each := range values {
		fmt.Fprintf(&out, "%d:%s", len(each), each)
	}
	return out.String()
}
