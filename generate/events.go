package generate

import (
	"fmt"
	"math/rand/v2"
)

const (
	// blockSize is how many events make one exchange.
	blockSize = 6
	// fixedBlocks is how many first exchanges of a session take each shape
	// in turn, so that every session has every kind of event.
	fixedBlocks = 4
)

// slot is what sort of event a place in an exchange is for.
type slot int

// The slots that exchanges are made of.
const (
	// asks is a turn a person typed.
	asks slot = iota
	// says is a plain turn of an agent.
	says
	// thinks is an agent's turn that holds only thinking.
	thinks
	// uses is an agent's turn that goes on to use a tool.
	uses
	// calls is a tool call, and gives its result.
	calls
	gives
	// cuts is where the conversation was compacted.
	cuts
	// sums is the summary written then.
	sums
	// reminds is a turn of the harness's.
	reminds
	// lost is a finding: something that could not be read.
	lost
	// declines is a refusal.
	declines
)

// shapes are the kinds of exchange. Every result follows its call. The
// last two are the rare ones.
var shapes = [fixedBlocks][blockSize]slot{
	{asks, uses, calls, gives, calls, gives},
	{asks, says, asks, thinks, says, says},
	{cuts, sums, reminds, asks, thinks, says},
	{asks, lost, calls, gives, declines, says},
}

// shapeOf is which shape the b-th exchange of a session takes.
func (m *Made) shapeOf(s *session, b int) int {
	if b < fixedBlocks {
		return (b + s.n) % fixedBlocks
	}
	switch r := m.draw(s.n, 1<<30+b).IntN(40); {
	case r < 2:
		return 2 + r
	default:
		return r % 2
	}
}

// slotOf is what the i-th event of a session is.
func (m *Made) slotOf(s *session, i int) slot {
	return shapes[m.shapeOf(s, i/blockSize)][i%blockSize]
}

// keyOf names the i-th event of a session.
func (m *Made) keyOf(s *session, i int) string {
	return fmt.Sprintf("made-%x/%d/%d", m.plan.Seed, s.n, i)
}

// filled is the words of one event, and what goes with them.
type filled struct {
	// text is what was said, typed in, given back or thought.
	text string
	// tool is a call's.
	tool string
	// failed says a result is an error.
	failed bool
}

// content is what the i-th event of a session holds: what was planted
// there, or filler. A planted result does not fail.
func (m *Made) content(s *session, i int) filled {
	what := m.slotOf(s, i)
	r := m.draw(s.n, i)
	got := fill(r, what, i)
	planted, ok := s.plants[i]
	if !ok {
		return got
	}
	got.text, got.failed = planted.text, false
	if planted.tool != "" {
		got.tool = planted.tool
	}
	return got
}

// fill writes the filler for a slot.
func fill(r *rand.Rand, what slot, i int) filled {
	switch what {
	case calls:
		return filled{tool: pick(r, tools), text: callInput(r)}
	case gives:
		return result(r, i)
	default:
		return filled{text: opening[what] + passage(r)}
	}
}

// result is a filler result, some of them long and some failed. The first
// of a fixed exchange fails, so that a short session has a failure.
func result(r *rand.Rand, i int) filled {
	first := i < fixedBlocks*blockSize && i%blockSize == 3
	switch {
	case first || r.IntN(12) == 0:
		text := "error: the " + pick(r, nouns) + " was not found"
		return filled{text: text, failed: true}
	case r.IntN(12) == 0:
		return filled{text: listing(r, 100+r.IntN(200))}
	}
	return filled{text: listing(r, 1+r.IntN(4))}
}

// callID joins the call at i of a session to its result.
func callID(n, i int) string {
	return fmt.Sprintf("made-call-%d-%d", n, i)
}
