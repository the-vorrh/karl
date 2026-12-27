package sessions

import (
	"time"

	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// vultureRead is the vulture whose readers claudeMarks and codexMarks
// follow. A new release may carry something new from line to line.
const vultureRead = "v0.2.2"

// readOnRevision numbers what a saved state means. A state of another is
// not read on from, so raising any part drops every state and index.
const readOnRevision = revision + ".1 " + vultureRead

// saved is what one read of a transcript got to.
type saved struct {
	Revision string
	// Offset is the bytes of whole lines read, and Lines their count.
	Offset, Lines int64
	// Tail is the hash of the stretch just before Offset.
	Tail []byte
	// Chooser is what later lines need of earlier ones, on karl's side,
	// and Claude or Codex on vulture's.
	Chooser keptChooser
	Claude  *claudeMarks `json:",omitempty"`
	Codex   *codexMarks  `json:",omitempty"`
}

// keptChooser is a chooser between two lines.
type keptChooser struct {
	Position, CalledAt   int64
	LastLine             int64
	LastSession          string
	LastWhen             time.Time
	Cwd, Branch, Version string
	Names                map[vulturev1.NameKind]string
	Queued               []keptMessage
	// Held is a finding a later line has still to release, as protobuf.
	Held []byte
}

// keptMessage is a message still in the queue.
type keptMessage struct {
	Text  string
	Typed time.Time
}

// kept is the chooser as it stands, apart from itself.
func (to *chooser) kept() keptChooser {
	made := keptChooser{Position: to.position, CalledAt: to.calledAt,
		LastLine: to.last.line, LastSession: to.last.session,
		LastWhen: to.last.when, Cwd: to.where.cwd,
		Branch: to.where.branch, Version: to.where.version,
		Names: map[vulturev1.NameKind]string{}}
	for kind, name := range to.names {
		made.Names[kind] = name
	}
	// What vulture made of JSON marshals, and no finding is nothing.
	made.Held, _ = proto.Marshal(to.held)
	for _, each := range to.waiting.waiting {
		made.Queued = append(made.Queued,
			keptMessage{Text: each.text, Typed: each.typed})
	}
	return made
}

// restore puts the chooser back where it was.
func (to *chooser) restore(was keptChooser) {
	to.position, to.calledAt = was.Position, was.CalledAt
	to.last = stamped{line: was.LastLine, session: was.LastSession,
		when: was.LastWhen}
	to.where = setting{cwd: was.Cwd, branch: was.Branch,
		version: was.Version}
	for kind, name := range was.Names {
		to.names[kind] = name
	}
	held := new(vulturev1.Event)
	if len(was.Held) > 0 && proto.Unmarshal(was.Held, held) == nil {
		to.held = held
	}
	for _, each := range was.Queued {
		to.waiting.waiting = append(to.waiting.waiting,
			message{text: each.Text, typed: each.Typed})
	}
}
