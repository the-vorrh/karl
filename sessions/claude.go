package sessions

import (
	"context"
	"slices"
)

// clearer is a line that settles a compaction left open and does nothing
// else: a turn with no words, time or id.
const clearer = `{"type":"user"}` + "\n"

// claudeMarks are the lines of a transcript read so far that vulture must
// see again before it can read more, beside those looked up.
//
// Vulture's Claude Code reader keeps only lookups by uuid, call id and
// time, and these four things, so handing it the lines is enough.
type claudeMarks struct {
	// First says whose format the file is, and Version is the first line
	// to name one, which vulture describes the session by.
	First, Version *spot
	// Boundary is the first compaction: after it a line can be a copy.
	Boundary *spot
	// Waiting is a compaction that no turn has followed.
	Waiting *spot
}

// keep takes a new whole line, and returns what to index it under.
func (m *claudeMarks) keep(at spot, line []byte) []int64 {
	if m.First == nil {
		m.First = &at
	}
	found, ok := readFacts(line)
	if !ok {
		return nil
	}
	if found.versioned && m.Version == nil {
		m.Version = &at
	}
	switch {
	case found.turn:
		m.Waiting = nil
	case found.boundary:
		if m.Boundary == nil {
			m.Boundary = &at
		}
		m.Waiting = &at
	}
	return found.refs()
}

// ask notes what a new line looks up.
func (m *claudeMarks) ask(want *wanted, line []byte) {
	found, ok := readFacts(line)
	if !ok {
		return
	}
	for _, call := range found.answers {
		want.refs[ref(byCall, call)] = true
	}
	for _, uuid := range found.preserved {
		want.refs[ref(byUUID, uuid)] = true
	}
	if found.stamp != "" {
		want.stamps[ref(byStamp, found.stamp)] = true
	}
	want.compacted = want.compacted || found.boundary
}

// lay gives the lines to hand vulture before the new part.
//
// They are in the order they were written, which with every line of a
// shared time among them, leaves each a copy or not as it was.
func (m *claudeMarks) lay(ctx context.Context, from *finder,
	want *wanted) ([]piece, error) {
	chosen := map[int64]spot{}
	copies := m.Boundary != nil || want.compacted
	for _, at := range m.spots() {
		if err := from.marked(at, chosen); err != nil {
			return nil, err
		}
	}
	err := from.find(ctx, want.refs, chosen, want.stampsOf)
	if err == nil && copies {
		err = from.find(ctx, want.stamps, chosen, nil)
	}
	if err != nil {
		return nil, err
	}
	return m.ordered(chosen), nil
}

// stampsOf adds the time of a line that will be handed back, so that the
// lines it may be a copy of go with it.
func (want *wanted) stampsOf(line []byte) {
	if found, ok := readFacts(line); ok && found.stamp != "" {
		want.stamps[ref(byStamp, found.stamp)] = true
	}
}

// ordered puts the chosen lines in order, and among them a line that
// settles whatever compaction they opened: before the one still waiting,
// which stays where it was, and else last.
func (m *claudeMarks) ordered(chosen map[int64]spot) []piece {
	made := inOrder(chosen)
	at := len(made)
	if m.Waiting != nil {
		at = slices.IndexFunc(made, func(each piece) bool {
			return each.at.Line == m.Waiting.Line
		})
	}
	// Nothing is before the first line to have opened anything.
	if at == 0 {
		return made
	}
	return slices.Insert(made, at, piece{made: clearer})
}

// resumes reports whether these marks can be read on from.
func (m *claudeMarks) resumes() bool { return true }

// refs are what a line can be found by.
func (m *claudeMarks) refs(line []byte) []int64 {
	if found, ok := readFacts(line); ok {
		return found.refs()
	}
	return nil
}

// spots are the lines the marks name.
func (m *claudeMarks) spots() []*spot {
	var made []*spot
	for _, at := range []*spot{m.First, m.Version, m.Boundary,
		m.Waiting} {
		if at != nil {
			made = append(made, at)
		}
	}
	return made
}
