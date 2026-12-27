package sessions

import (
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/the-vorrh/vulture"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// revision numbers how a session is read. Raise it when a change here, or
// in vulture, makes the same session read differently, so that every
// session is read again.
const revision = "3"

// logSuffix ends the name of a database's write-ahead log.
const logSuffix = "-wal"

// stamp changes whenever a session does. It is made from the listing, and
// for a database from its files too. Empty means always read the session.
//
// A listing's title and parent are included, since they can change while
// the transcript does not.
func stamp(platform string, session *vulturev1.Session) string {
	// A session built by hand may say nothing to tell a change by.
	if !session.HasModified() && !rowsOnly(platform) {
		return ""
	}
	modified := session.GetModified().AsTime().UnixNano()
	parts := []string{strconv.FormatInt(session.GetBytes(), 10),
		strconv.FormatInt(modified, 10), session.GetTitle(),
		session.GetParentSession()}
	if rowsOnly(platform) {
		files, ok := databaseStamp(session.GetPath())
		if !ok {
			return ""
		}
		parts = append(parts, files)
	}
	return revision + ":" + digest(strings.Join(parts, "\x00"))
}

// rowsOnly reports whether a harness keeps sessions in SQLite, where a
// listing has no size, only the session row's own update time.
func rowsOnly(platform string) bool {
	switch vulture.Harness(platform) {
	case vulture.HarnessCrush, vulture.HarnessOpencode,
		vulture.HarnessAgy:
		return true
	}
	return false
}

// databaseStamp describes the database and its log. A session row's time
// is not sure to move with every write, and crush's counts whole seconds;
// these files do change, though sessions that share them change together.
func databaseStamp(path string) (string, bool) {
	var made []string
	for _, name := range []string{path, path + logSuffix} {
		info, err := os.Stat(name)
		switch {
		case err == nil:
			made = append(made, sized(info))
		case name == path:
			return "", false
		}
	}
	return strings.Join(made, " "), true
}

// sized is a file's size and time of writing.
func sized(info fs.FileInfo) string {
	return strconv.FormatInt(info.Size(), 10) + "@" +
		strconv.FormatInt(info.ModTime().UnixNano(), 10)
}
