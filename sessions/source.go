package sessions

import (
	"fmt"
	"strings"
	"time"

	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"google.golang.org/protobuf/proto"
)

// Source returns one listed session and its items in order. The items can
// be ranged over more than once, each time reading the session afresh.
//
// note is handed each finding as the read reaches it. It may be nil, and
// then a torn last line and a summary not yet written go unsaid, as those
// two make no item.
//
// Its Stamp is taken now, before anything is read. Whole stays false: a
// session is only ever added to in what is kept.
func Source(library *vulture.Library, session *vulturev1.Session,
	note func(*vulturev1.Finding)) stream.Source {
	return sourceAt(library, session, note, time.Now())
}

// sourceAt is Source at a time, which says what was written to lately.
func sourceAt(library *vulture.Library, session *vulturev1.Session,
	note func(*vulturev1.Finding), now time.Time) stream.Source {
	platform := string(library.Harness(session))
	asked := reading{library: library, session: session, note: note,
		platform: platform, books: &books{}}
	about, _ := proto.Clone(session).(*vulturev1.Session)
	made := stream.Source{Origin: session.GetPath(), Items: asked.items,
		Stamp: stamp(platform, session), Session: stream.Session{
			Key: sessionKey(platform, session), Platform: platform,
			About: about}}
	made.Account = asked.account
	if asked.growsLarge(now) {
		made.ReadOn = asked.readOn
	}
	return made
}

// reading is one session to be read.
type reading struct {
	// library holds the session.
	library *vulture.Library
	// session is the listed session.
	session *vulturev1.Session
	// note receives findings, and may be nil.
	note func(*vulturev1.Finding)
	// platform is the harness's short name.
	platform string
	// books keep what became of the session's units.
	books *books
}

// items yields every item, or the error that stops the read.
func (asked reading) items(yield func(stream.Item, error) bool) {
	to := newChooser(asked.platform, asked.session.GetId())
	asked.open()
	for each, err := range asked.feed() {
		if err != nil {
			yield(stream.Item{}, fmt.Errorf("sessions: %s: %w",
				asked.session.GetPath(), err))
			return
		}
		if !asked.hand(to.take(each), each, yield) {
			return
		}
	}
	asked.shut()
}

// hand accounts for one thing read and yields what it gave.
func (asked reading) hand(items []stream.Item, each fed,
	yield func(stream.Item, error) bool) bool {
	if each.queued != nil {
		asked.books.now.gave(items)
	} else {
		asked.tell(each.of.GetFinding())
		asked.books.now.saw(each.of, items)
	}
	for _, item := range items {
		if !yield(item, nil) {
			return false
		}
	}
	return true
}

// tell passes a finding on, when there is one and somebody to take it.
func (asked reading) tell(finding *vulturev1.Finding) {
	if finding != nil && asked.note != nil {
		asked.note(finding)
	}
}

// growsLarge reports whether the session is a transcript that may still be
// added to and is large enough to read on in. A compressed one never
// grows, and one not written to lately is taken for finished.
func (asked reading) growsLarge(now time.Time) bool {
	written := asked.session.GetModified().AsTime()
	return (asked.platform == claude || asked.platform == codex) &&
		asked.session.GetBytes() >= readOnFrom &&
		!strings.HasSuffix(asked.session.GetPath(), packed) &&
		!written.Before(now.Add(-ReadOnWithin))
}
