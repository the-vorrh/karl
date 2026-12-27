package sessions

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"

	"github.com/the-vorrh/vulture"
	// The driver vulture reads databases with.
	_ "modernc.org/sqlite"
)

// How many units a session has in its database, counted by karl itself. A
// unit is a row vulture reads as a record.
var unitsOf = map[string]string{
	string(vulture.HarnessCrush): `SELECT count(*) FROM messages
		WHERE session_id = ?1`,
	string(vulture.HarnessOpencode): `SELECT
		(SELECT count(*) FROM session_message WHERE session_id = ?1) +
		(SELECT count(*) FROM session_part p JOIN session_message m
		ON m.id = p.message_id WHERE p.session_id = ?1)`,
	string(vulture.HarnessAgy): `SELECT count(*) FROM steps WHERE EXISTS
		(SELECT 1 FROM trajectory_meta WHERE cascade_id = ?1)`,
}

// unitsIn asks a database how many units a session has. It opens it as
// vulture does, so that nothing is ever written.
func unitsIn(ctx context.Context, path, platform,
	session string) (n int64, err error) {
	mode, err := readingMode(ctx, path)
	if err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", address(path, mode))
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	err = db.QueryRowContext(ctx, unitsOf[platform], session).Scan(&n)
	return n, err
}

// address is a database's, with how it is to be opened.
func address(path, mode string) string {
	escaped := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23")
	return "file:" + escaped.Replace(path) + "?" + mode +
		"&_pragma=busy_timeout(5000)"
}

// readingMode chooses how to open a database without writing by it: through
// a log without its shared memory, plainly beside a journal, and as
// unchanging when in that mode with no log at all.
func readingMode(ctx context.Context, path string) (string, error) {
	const plain, unchanging = "mode=ro", "immutable=1"
	switch {
	case present(path + logSuffix):
		return "mode=ro&readonly_shm=1", nil
	case present(path + "-journal"):
		return plain, nil
	}
	db, err := sql.Open("sqlite", address(path, unchanging))
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }()
	var version string
	const header = `SELECT hex(substr(data, 19, 1)) FROM sqlite_dbpage
		WHERE pgno = 1`
	err = db.QueryRowContext(ctx, header).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if version == "02" {
		return unchanging, nil
	}
	return plain, nil
}

// present reports whether there is a file at path.
func present(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
