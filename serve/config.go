package serve

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/the-vorrh/karl/archive"
	"github.com/the-vorrh/karl/lines"
)

const (
	// socketName and indexName are karl's files within its folder.
	socketName = "karl.sock"
	indexName  = "index"
	lockName   = "karl.lock"
	// longestSocket is the longest path a unix socket can have here.
	longestSocket = 103
)

// Home is where one harness keeps its sessions.
type Home struct {
	// Harness is claude, codex, crush, opencode, gemini or agy.
	Harness string
	// Path is what vulture's home for that harness takes: the projects
	// directory, the codex home, a database, or the directory above
	// .gemini or of agy's data.
	Path string
}

// Timing is how often and how hard a server works. Zero takes the default.
type Timing struct {
	// Every is the wait between passes.
	Every time.Duration
	// Recheck is how often everything is checked against its mark again,
	// and what failed is tried again.
	Recheck time.Duration
	// Relist is how long a long load goes on before looking for what is
	// newer.
	Relist time.Duration
	// FollowEvery is the least time between follows during a load.
	FollowEvery time.Duration
	// Retry is the first pause after the store fails, and MaxPause the
	// longest.
	Retry, MaxPause time.Duration
	// Rest is how long to rest for each unit of time worked. Under zero
	// is none.
	Rest float64
}

// Config is everything a server is told.
type Config struct {
	// Dir is karl's own folder, for the socket and the index.
	Dir string
	// Database is the store's url.
	Database string
	Homes    []Home
	Archives []archive.Dir
	// Events are folders of conversations kept as events, a line each.
	Events []lines.Dir
	// Known holds "harness word" for each type, or loss, that the person
	// says is known, so that it raises no alarm.
	Known map[string]bool
	// MinFree is the free disk, in bytes, below which nothing is collected.
	MinFree uint64
	// MemoryLimit is the bytes of memory karl keeps within, by
	// collecting more often as it nears them, or zero for no limit.
	MemoryLimit uint64
	Answerer    Answerer
	// Book is what has been measured, and may be nil.
	Book Book
	// Logger may be nil, and then nothing is logged.
	Logger *slog.Logger
	// Journal is told of each question and its answer, and may be nil.
	Journal *slog.Logger
	Timing  Timing
}

// filled gives each zero timing its default.
func (t Timing) filled() Timing {
	t.Every = cmp.Or(t.Every, 30*time.Second)
	t.Recheck = cmp.Or(t.Recheck, time.Hour)
	t.Relist = cmp.Or(t.Relist, 5*time.Minute)
	t.FollowEvery = cmp.Or(t.FollowEvery, 30*time.Second)
	t.Retry = cmp.Or(t.Retry, time.Second)
	t.MaxPause = cmp.Or(t.MaxPause, time.Minute)
	t.Rest = cmp.Or(t.Rest, 0.25)
	return t
}

// check refuses a config that would leave anything to a default place.
func (c Config) check() error {
	switch {
	case c.Database == "":
		return errors.New("serve: no database named")
	case c.Answerer == nil:
		return errors.New("serve: nothing to answer with")
	case c.MinFree == 0:
		return errors.New("serve: no least free disk set")
	case len(filepath.Join(c.Dir, socketName)) > longestSocket:
		return fmt.Errorf("serve: %q is too long for a socket", c.Dir)
	}
	named := []string{c.Dir}
	for _, h := range c.Homes {
		if _, ok := homes[h.Harness]; !ok {
			const unknown = "serve: unknown harness %q"
			return fmt.Errorf(unknown, h.Harness)
		}
		named = append(named, h.Path)
	}
	for _, d := range c.Archives {
		named = append(named, d.Path)
	}
	for _, d := range c.Events {
		named = append(named, d.Path)
	}
	return whole(named)
}

// whole refuses a path that depends on where karl was started.
func whole(paths []string) error {
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("serve: %q is not a whole path", path)
		}
	}
	return nil
}
