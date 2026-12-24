package export

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Counts says what an export wrote and what it could not.
type Counts struct {
	// Conversations and Messages are what was written, and Events the
	// events of karl's that the conversations hold.
	Conversations, Messages, Events int
	// Left are the things with no place in the format, by name.
	Left map[string]int
	// Changed are the things written otherwise than karl holds them.
	Changed map[string]int
}

// The things the format has no place for.
const (
	leftBoundary = "compaction boundaries"
	leftFinding  = "findings"
	leftRecord   = "records of directory, branch, version or withdrawal"
	leftRefusal  = "refusals"
	leftUsage    = "token counts"
	leftName     = "agent names"
	leftSuper    = "titles other than the present one"
	leftCallID   = "tool call ids"
	leftExit     = "exit codes"
	leftDuration = "tool durations"
	leftEffort   = "effort settings"
	// #nosec G101 -- words for what an export leaves out
	leftTokens   = "per-turn token counts"
	leftMedium   = "media other than the harness"
	leftParent   = "a subagent's parent"
	leftPlatform = "the session's platform, folder and project"
	leftEmpty    = "sessions with nothing to write"
)

// The things written otherwise.
const (
	changedKind   = "turn kinds written as hidden messages"
	changedRole   = "turns with no role written as the user's"
	changedSplit  = "turns split, thinking apart from words"
	changedMoved  = "results moved up to follow their calls"
	changedSaid   = "results moved above what was said as the tool ran"
	changedUntold = "shown turns whose kind the format does not keep"
	changedUntied = "results no longer tied to a call"
	changedBlock  = "result blocks that are not words, written as JSON"
	changedStatus = "cancelled results written as plain ones"
	changedTool   = "results of no known call, under no tool's name"
)

// left counts something with no place.
func (c *Counts) left(what string) {
	if c.Left == nil {
		c.Left = map[string]int{}
	}
	c.Left[what]++
}

// changed counts something written otherwise.
func (c *Counts) changed(what string) {
	if c.Changed == nil {
		c.Changed = map[string]int{}
	}
	c.Changed[what]++
}

// String writes the counts as lines of text.
func (c Counts) String() string {
	var out strings.Builder
	fmt.Fprintf(&out, "%d conversations, %d messages, of %d events\n",
		c.Conversations, c.Messages, c.Events)
	listed(&out, "no place in the format", c.Left)
	listed(&out, "written otherwise", c.Changed)
	return out.String()
}

// listed writes one of the two lists, by name.
func listed(out *strings.Builder, head string, of map[string]int) {
	if len(of) == 0 {
		return
	}
	out.WriteString(head + ":\n")
	for _, what := range slices.Sorted(maps.Keys(of)) {
		fmt.Fprintf(out, "  %s: %d\n", what, of[what])
	}
}
