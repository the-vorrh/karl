package sessions

import (
	"slices"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// accountant says what became of each unit of a session as it is read. A
// unit is a line of a transcript, a row or a message.
type accountant struct {
	account stream.Account
	// isLines says units are lines, which are counted as they pass.
	isLines bool
	// byID says units are messages told apart by id, numbered in ids.
	byID bool
	ids  map[string]int64
	// placed counts the rows numbered by their line, for want of an id.
	placed int64
	// lines are the claims of the lines not yet accounted for, first
	// that after done. It is empty for a source that is not lines.
	lines []claim
	done  int64
	// unit is the one whose events are coming in, and kept says one of
	// its items was given.
	unit   int64
	events []*vulturev1.Event
	kept   bool
}

// passed takes a whole line of a transcript as it goes by, keeping none of
// it but its claim.
func (a *accountant) passed(line []byte) { a.took(claimOf(line)) }

// took counts a line by its claim.
func (a *accountant) took(line claim) {
	a.account.Units++
	a.lines = append(a.lines, line)
}

// beyond reports whether a line has not passed whole: one still being
// written, which the next read counts.
func (a *accountant) beyond(unit int64) bool {
	return a.isLines && unit > a.done+int64(len(a.lines))
}

// saw takes an event of a unit, and the items it gave. What cites an
// earlier unit than the one in hand was accounted for with it.
func (a *accountant) saw(of *vulturev1.Event, items []stream.Item) {
	unit := a.unitOf(of)
	if of.GetRecord().HasAbout() {
		a.account.Version = stream.TypeName(of.GetRecord().GetAbout().
			GetFormat().GetHarnessVersion())
	}
	// A line accounted for already is not counted over, as it would be
	// when something cites it from a later read.
	if unit == 0 || unit <= a.done || a.beyond(unit) {
		return
	}
	if unit > a.unit {
		a.settle()
		a.unit = unit
	}
	if unit == a.unit {
		a.events = append(a.events, of)
	}
	for _, item := range items {
		// A result given on a copy had its media taken out.
		if of.HasResult() && item.Event != of {
			a.lose()
		}
	}
	a.gave(items)
}

// gave notes the items given, which keep the unit they cite.
func (a *accountant) gave(items []stream.Item) {
	for _, item := range items {
		a.kept = a.kept || a.unitOf(item.Event) == a.unit
	}
}

// lose notes media taken from a result that is kept.
func (a *accountant) lose() { a.account.Lose(stream.Media + " result") }

// settle accounts for the unit in hand, and for any lines before it that
// nothing was said of.
func (a *accountant) settle() {
	if a.unit == 0 {
		return
	}
	for a.done+1 < a.unit && len(a.lines) > 0 {
		a.count(a.next(), nil, false)
	}
	var line claim
	if len(a.lines) > 0 {
		line = a.next()
	}
	a.count(line, a.events, a.kept)
	a.unit, a.events, a.kept = 0, a.events[:0], false
}

// next takes the next line's claim.
func (a *accountant) next() claim {
	line := a.lines[0]
	a.lines = a.lines[1:]
	a.done++
	return line
}

// close accounts for what is left, and gives the account.
func (a *accountant) close() stream.Account {
	a.settle()
	for len(a.lines) > 0 {
		a.count(a.next(), nil, false)
	}
	return a.account
}

// count says what became of one unit.
func (a *accountant) count(line claim, events []*vulturev1.Event,
	kept bool) {
	kind := claimed(events)
	switch {
	case line.blank:
		a.account.Count(stream.UnitBlank, "")
	case slices.ContainsFunc(events, overCap):
		a.account.Count(stream.UnitOverCap, line.kind)
	case len(events) == 0:
		a.account.Count(stream.UnitUnaccounted, line.kind)
	case slices.ContainsFunc(events, found(unreadableKinds...)):
		a.account.Count(stream.UnitMalformed, kind)
	case slices.ContainsFunc(events, found(unknownKind)):
		a.account.Count(stream.UnitUnknown, kind)
	case kept:
		a.account.Count(stream.UnitKept, kind)
	case slices.ContainsFunc(events, holdsMore):
		a.account.Count(stream.UnitLeft, kind)
	default:
		a.account.Count(stream.UnitBare, kind)
	}
}

// The findings that say a unit could not be read, or was not known.
var (
	unreadableKinds = []vulturev1.FindingKind{
		vulturev1.FindingKind_FINDING_KIND_UNREADABLE,
		vulturev1.FindingKind_FINDING_KIND_TORN}
	unknownKind = vulturev1.FindingKind_FINDING_KIND_UNKNOWN_TYPE
)

// found reports whether an event is a finding of one of the kinds.
func found(kinds ...vulturev1.FindingKind) func(*vulturev1.Event) bool {
	return func(of *vulturev1.Event) bool {
		return of.HasFinding() &&
			slices.Contains(kinds, of.GetFinding().GetKind())
	}
}

// holdsMore reports whether an event is more than the record of its line, a
// finding about it or a count of what it used, which karl keeps none of.
func holdsMore(of *vulturev1.Event) bool {
	return !of.HasRecord() && !of.HasFinding() && !of.HasUsage()
}

// claimed is the type a unit's record gives it.
func claimed(events []*vulturev1.Event) string {
	for _, of := range events {
		if record := of.GetRecord(); record != nil {
			return typed(record.GetType(), record.GetSubtype())
		}
	}
	return ""
}

// typed joins a type and subtype as an account gives them.
func typed(kind, subtype string) string {
	if subtype == "" {
		return stream.TypeName(kind)
	}
	return stream.TypeName(kind) + "/" + stream.TypeName(subtype)
}
