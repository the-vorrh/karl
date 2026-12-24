package sessions

import (
	"context"
	"slices"
)

// closer is a line made up for vulture, which closes every call and does
// nothing else.
const closer = `{"type":"turn_context","payload":{}}` + "\n"

// codexMarks are the lines of a rollout read so far that vulture must see
// again before it can read more, beside the calls looked up.
//
// Each stands for something vulture's reader carries between lines. It
// carries more to count usage, which karl gives nothing of.
type codexMarks struct {
	// First says whose format the file is, and Meta describes it.
	First, Meta *spot
	// Context is the last turn_context, which names the model.
	Context *spot
	// Mode is the first turn, which says which form turns come in.
	Mode             *spot
	Legacy, Itemized bool
	// Folded is a compaction written whole, and Waiting one with no
	// summary yet.
	Folded, Waiting *spot
	// Thinking are the reasoning lines no turn has taken, and Open the
	// calls with no result.
	Thinking []spot
	Open     []openCall
}

// openCall is a call with no result yet, its line and those of the runs
// that belong to it.
type openCall struct {
	ID    string
	Lines []spot
}

// keep takes a new whole line, and returns what to index it under.
func (m *codexMarks) keep(at spot, line []byte) []int64 {
	if m.First == nil {
		m.First = &at
	}
	found, ok := readRolled(line)
	switch {
	case !ok:
	case found.line == sessionMeta:
		if m.Meta == nil {
			m.Meta = &at
		}
	case found.line == turnContext:
		m.Context, m.Open = &at, nil
	case found.read():
		m.follow(at, found)
		return m.refs(line)
	}
	return nil
}

// follow does what vulture does with a line it reads, in its order.
func (m *codexMarks) follow(at spot, found rolled) {
	kind, item := found.payload.Type, found.payload.Item.Type
	switch {
	case found.line == compactedLine:
		m.compacted(at)
	case kind == contextCompacted:
		m.contextCompacted(at)
	case kind == itemCompleted && item != "UserMessage" &&
		item != "AgentMessage":
		m.ran(at, found)
	case found.line == usageRecord || kind == tokenCount:
		// These settle no compaction, and bear only on usage.
	case kind == reasoning:
		m.Thinking = append(m.Thinking, at)
	default:
		m.Folded, m.Waiting = nil, nil
		m.said(at, kind)
		m.called(at, found)
	}
}

// compacted takes a compaction's summary, which ends one waiting or else
// is a whole compaction.
func (m *codexMarks) compacted(at spot) {
	if m.Waiting != nil {
		m.Waiting = nil
		return
	}
	m.Folded = &at
}

// contextCompacted takes the other line of a compaction, which one just
// written whole has no more to say about.
func (m *codexMarks) contextCompacted(at spot) {
	if m.Folded != nil {
		m.Folded = nil
		return
	}
	m.Waiting = &at
}

// said takes a turn, which takes the reasoning before it. The first turn
// settles which form turns come in, and the other form is then passed over.
func (m *codexMarks) said(at spot, kind string) {
	legacy := kind == userMessage || kind == agentMessage
	switch {
	case legacy && !m.Itemized:
		if !m.Legacy {
			m.Mode, m.Legacy = &at, true
		}
	case kind == itemCompleted && !m.Legacy:
		if !m.Itemized {
			m.Mode, m.Itemized = &at, true
		}
	default:
		return
	}
	m.Thinking = nil
}

// called opens a call, or closes the one a result answers.
func (m *codexMarks) called(at spot, found rolled) {
	if id := found.callID(); id != "" {
		m.Open = append(m.Open, openCall{ID: id, Lines: []spot{at}})
	}
	if id := found.answered(); id != "" {
		m.Open = slices.DeleteFunc(m.Open,
			func(each openCall) bool { return each.ID == id })
	}
}

// ran keeps a command's run with the call vulture gives it to: the one of
// its id, or the only one open.
func (m *codexMarks) ran(at spot, found rolled) {
	run := found.payload.Item
	if run.Type != "CommandExecution" || run.Status == "in_progress" {
		return
	}
	to := slices.IndexFunc(m.Open,
		func(each openCall) bool { return each.ID == run.ID })
	if to < 0 && len(m.Open) == 1 {
		to = 0
	}
	if to >= 0 {
		m.Open[to].Lines = append(m.Open[to].Lines, at)
	}
}

// ask notes the call a new result answers.
func (m *codexMarks) ask(want *wanted, line []byte) {
	if found, ok := readRolled(line); ok && found.answered() != "" {
		want.refs[ref(byCall, found.answered())] = true
	}
}

// refs are what the line can be found by: the id of the call it makes.
func (m *codexMarks) refs(line []byte) []int64 {
	if found, ok := readRolled(line); ok && found.callID() != "" {
		return []int64{ref(byCall, found.callID())}
	}
	return nil
}

// spots are the lines the marks name.
func (m *codexMarks) spots() []*spot {
	var made []*spot
	for _, at := range []*spot{m.First, m.Meta, m.Context, m.Mode,
		m.Folded, m.Waiting} {
		if at != nil {
			made = append(made, at)
		}
	}
	for i := range m.Thinking {
		made = append(made, &m.Thinking[i])
	}
	for _, call := range m.Open {
		for i := range call.Lines {
			made = append(made, &call.Lines[i])
		}
	}
	return made
}

// lay gives the lines to hand vulture before the new part: those that
// describe it, the calls looked up, then what stands, with no other call
// left open among it.
func (m *codexMarks) lay(ctx context.Context, from *finder,
	want *wanted) ([]piece, error) {
	chosen := map[int64]spot{}
	for _, at := range m.spots() {
		if err := from.marked(at, chosen); err != nil {
			return nil, err
		}
	}
	calls := map[int64]spot{}
	if err := from.find(ctx, want.refs, calls, nil); err != nil {
		return nil, err
	}
	delete(chosen, m.First.Line)
	made := append([]piece{{at: *m.First}}, inOrder(calls)...)
	made = append(made, piece{made: closer})
	return append(made, inOrder(chosen)...), nil
}

// resumes reports whether the rollout opens by describing itself, as codex
// writes one. Another could not be handed back line by line.
func (m *codexMarks) resumes() bool {
	return m.First != nil && m.Meta != nil && m.Meta.Line == m.First.Line
}
