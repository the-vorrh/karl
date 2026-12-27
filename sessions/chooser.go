package sessions

import (
	"cmp"
	"slices"
	"time"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// chooser picks which of one session's events are items. It holds what
// later lines need of earlier ones, and never the session.
type chooser struct {
	platform, session string
	// run counts the events of the record being read.
	run run
	// position is how many items have been given out.
	position int64
	// last is the latest record.
	last stamped
	// where is the last directory, branch and version a record gave.
	where setting
	// names are the names that stand, and calledAt the line that last
	// named the agent.
	names    map[vulturev1.NameKind]string
	calledAt int64
	// waiting holds the messages still queued.
	waiting queue
	// held is a finding that the next line may yet undo.
	held *vulturev1.Event
}

// stamped is the latest record's line and time, for what has no time of
// its own, and the session it claims.
type stamped struct {
	line    int64
	session string
	when    time.Time
}

// setting is where a session was running.
type setting struct{ cwd, branch, version string }

// moved takes what a record says of where it ran, and reports whether that
// differs. What a record leaves unsaid has not changed.
func (now *setting) moved(record *vulturev1.Record) bool {
	was := *now
	now.cwd = cmp.Or(record.GetCwd(), now.cwd)
	now.branch = cmp.Or(record.GetGitBranch(), now.branch)
	now.version = cmp.Or(record.GetVersion(), now.version)
	return *now != was
}

// newChooser starts a session.
func newChooser(platform, session string) *chooser {
	return &chooser{platform: platform, session: session,
		names: map[vulturev1.NameKind]string{}}
}

// take returns the items one thing read gives rise to.
func (to *chooser) take(each fed) []stream.Item {
	if each.queued != nil {
		return to.queued(each.queued, each.line)
	}
	released := to.release(vulture.Cite(each.of).GetLine())
	return append(released, to.choose(each.of)...)
}

// choose returns an event as an item, unless it is one left out. Usage is
// accounting and is never one.
func (to *chooser) choose(of *vulturev1.Event) []stream.Item {
	switch {
	case of.HasRecord():
		return to.noted(of)
	case of.HasTurn():
		return to.turn(of)
	case of.HasName():
		return to.name(of)
	case of.HasFinding():
		return to.finding(of)
	case of.HasCall():
		return to.unless(of.GetCall().HasCopyOf(), of, of)
	case of.HasResult():
		copied := of.GetResult().HasCopyOf()
		return to.unless(copied, of, withoutMedia(of))
	case of.HasBoundary(), of.HasRefusal():
		return to.unless(false, of, of)
	}
	return nil
}

// noted gives a record that says the session moved, or was withdrawn.
func (to *chooser) noted(of *vulturev1.Event) []stream.Item {
	record := of.GetRecord()
	to.last = stamped{line: record.GetCite().GetLine(),
		session: record.GetSession(), when: vulture.When(of)}
	moved := to.where.moved(record)
	withdrawn := record.GetWithdrawn() !=
		vulturev1.Withdrawn_WITHDRAWN_UNSPECIFIED
	return to.unless(!moved && !withdrawn, of, of)
}

// turn gives a turn that has words, thinking or an attachment. A preserved
// copy repeats one already given.
func (to *chooser) turn(of *vulturev1.Event) []stream.Item {
	turn := of.GetTurn()
	worded := slices.ContainsFunc(turn.GetTexts(), func(text string) bool {
		return text != ""
	})
	empty := !worded && len(turn.GetThinking()) == 0 &&
		len(turn.GetAttachments()) == 0
	copied := turn.HasCopyOf() ||
		turn.GetKind() == vulturev1.TurnKind_TURN_KIND_PRESERVED_COPY
	if !copied {
		to.waiting.delivered(turn)
	}
	return to.unless(empty || copied, of, of)
}

// name gives a name that changes what stands. A codex rollout can repeat
// the session_meta of the thread it came from, and of a nickname and a role
// on one line the nickname is the name.
func (to *chooser) name(of *vulturev1.Event) []stream.Item {
	name := of.GetName()
	line := name.GetCite().GetLine()
	kind, text := name.GetKind(), name.GetText()
	borrowed := to.platform == codex && line == to.last.line &&
		to.last.session != "" && to.last.session != to.session
	agent := kind == vulturev1.NameKind_NAME_KIND_AGENT
	second := agent && line == to.calledAt
	if agent && !borrowed {
		to.calledAt = line
	}
	standing, named := to.names[kind]
	left := borrowed || second || named && standing == text
	if !left {
		to.names[kind] = text
	}
	return to.unless(left, of, of)
}

// finding gives a finding, since it is how a gap shows. A torn last line is
// read whole next time, and a summary may yet be written.
func (to *chooser) finding(of *vulturev1.Event) []stream.Item {
	switch of.GetFinding().GetKind() {
	case vulturev1.FindingKind_FINDING_KIND_TORN:
		return nil
	case vulturev1.FindingKind_FINDING_KIND_SUMMARY_MISSING:
		to.held = of
		return nil
	}
	return to.unless(false, of, of)
}

// release gives out a held finding once a later line has been read. One
// still held when the session ends is not given.
func (to *chooser) release(line int64) []stream.Item {
	if to.held == nil || line <= vulture.Cite(to.held).GetLine() {
		return nil
	}
	held := to.held
	to.held = nil
	return to.unless(false, held, held)
}

// unless gives an event as an item, unless it is left out. One left out is
// still counted, so that words arriving later do not rename the rest.
//
// read is the event as vulture made it, which names it, and given is what
// is handed on.
func (to *chooser) unless(left bool,
	read, given *vulturev1.Event) []stream.Item {
	key := to.key(read)
	if left {
		return nil
	}
	return to.item(key, to.when(read), given)
}

// item places an event after those already given.
func (to *chooser) item(key string, when time.Time,
	event *vulturev1.Event) []stream.Item {
	to.position++
	return []stream.Item{{Key: key, Time: when.UTC(),
		Position: to.position, Event: event}}
}

// when is an event's own time, or that of the record it is on.
func (to *chooser) when(of *vulturev1.Event) time.Time {
	own := vulture.When(of)
	if own.IsZero() && vulture.Cite(of).GetLine() == to.last.line {
		return to.last.when
	}
	return own
}
