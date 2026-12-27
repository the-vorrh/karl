package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// sessionKey names a session for good. A copy of a session, wherever it
// is kept, gets the same key, so one session is stored with the events of
// every copy. Nothing a growing session changes goes into it.
func sessionKey(platform string,
	session *vulturev1.Session) string {
	parts := []string{session.GetId()}
	switch platform {
	case claude:
		// Ids are reused: one can be filed in two projects, and
		// subagent ids repeat. The first record tells them apart.
		parent := session.GetParentSession()
		parts = append(parts, parent, began(session))
	case codex:
		// A thread can have several rollouts, and each keeps its name
		// when it is archived, copied or compressed.
		name := filepath.Base(session.GetPath())
		parts = append(parts, strings.TrimSuffix(name, packed))
	}
	return platform + ":" + digest(strings.Join(parts, "\x00"))
}

// began identifies the first line of a transcript that can tell it apart,
// which its copies share. A file with none yet, or one that cannot be read,
// is told apart by its path; reading its items then says what is wrong.
func began(session *vulturev1.Session) string {
	file, err := os.Open(session.GetPath())
	if err != nil {
		return session.GetPath()
	}
	defer file.Close()
	for seen, err := range vulture.Scan(file, session.GetId()) {
		if err != nil {
			break
		}
		for _, of := range seen.Events() {
			if mark, ok := identity(of); ok {
				return mark
			}
		}
	}
	return session.GetPath()
}

// identity is what sets one transcript apart from another: a record with a
// time, or a line that cannot be read, which makes events before any such
// record does. Neither changes once its line is written.
func identity(of *vulturev1.Event) (string, bool) {
	if record := of.GetRecord(); record.HasTime() {
		when := record.GetTime().AsTime().Format(time.RFC3339Nano)
		return when + " " + record.GetUuid(), true
	}
	found := of.GetFinding()
	if found == nil ||
		found.GetKind() == vulturev1.FindingKind_FINDING_KIND_TORN {
		return "", false
	}
	// A line past the cap is still counted while it grows.
	size := found.GetCount()
	if found.GetKind() == vulturev1.FindingKind_FINDING_KIND_OVER_CAP {
		size = 0
	}
	line := found.GetCite().GetLine()
	return fmt.Sprint(found.GetKind(), line, size), true
}
