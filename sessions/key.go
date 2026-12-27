package sessions

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// The platforms whose records are lines of a file, and Gemini, whose
// results can move.
const (
	claude = string(vulture.HarnessClaude)
	codex  = string(vulture.HarnessCodex)
	gemini = string(vulture.HarnessGemini)
)

// run counts the events one record holds, by their case, to tell them apart
// under one key.
type run struct {
	line   int64
	record string
	seen   map[string]int
}

// next returns the ordinal, from one, of an event within its record.
func (counted *run) next(at *vulturev1.Cite, what string) int {
	if counted.seen == nil || at.GetLine() != counted.line ||
		at.GetRecord() != counted.record {
		*counted = run{line: at.GetLine(), record: at.GetRecord(),
			seen: map[string]int{}}
	}
	counted.seen[what]++
	return counted.seen[what]
}

// key names an event for good: the platform, which case of event it is, its
// place in its record, its call id, the record, and what was said or done.
func (to *chooser) key(of *vulturev1.Event) string {
	at := vulture.Cite(of)
	what := strconv.Itoa(int(of.WhichOf()))
	ordinal := strconv.Itoa(to.run.next(at, what))
	call := cmp.Or(of.GetCall().GetId(), of.GetResult().GetCallId())
	// Gemini can move a result from its call's message to a later one as
	// the session grows, so it is named by the call it answers.
	asked := of.GetResult().GetCall().GetRecord()
	if to.platform == gemini && asked != "" && call != "" {
		return to.hashed(what, call, to.session, asked)
	}
	parts := []string{what, ordinal, call}
	parts = append(parts, to.record(at, vulture.When(of))...)
	return to.hashed(append(parts, content(of))...)
}

// queuedKey names a message delivered mid-turn. A queue line has no uuid,
// so the time it was written stands for one.
func (to *chooser) queuedKey(written string, of *vulturev1.Event) string {
	return to.hashed("queued", written, content(of))
}

// hashed makes a key of the platform and parts.
func (to *chooser) hashed(parts ...string) string {
	joined := strings.Join(append([]string{to.platform}, parts...), "\x00")
	return to.platform + ":" + digest(joined)
}

// record returns the parts of a key that say which record it is: its native
// id, and failing that its line and time.
func (to *chooser) record(at *vulturev1.Cite, when time.Time) []string {
	id := at.GetRecord()
	stamp := when.UTC().Format(time.RFC3339Nano)
	line := "line " + strconv.FormatInt(at.GetLine(), 10)
	switch {
	// A Claude Code uuid is its own wherever it is read, so history a
	// fork copies gets the source's keys.
	case to.platform == claude && id != "":
		return []string{id}
	// Codex item ids are not known to be unique, so the time is added.
	case to.platform == codex:
		return []string{to.session, cmp.Or(id, line), stamp}
	case id == "" || to.platform == claude:
		return []string{to.session, line, stamp}
	}
	return []string{to.session, id}
}

// digest stands for a text in a key.
func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
