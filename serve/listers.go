package serve

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"iter"
	"os"
	"path/filepath"

	"github.com/the-vorrh/karl/archive"
	"github.com/the-vorrh/karl/lines"
	"github.com/the-vorrh/karl/sessions"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture"
	"github.com/the-vorrh/vulture/agy"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/claude"
	"github.com/the-vorrh/vulture/codex"
	"github.com/the-vorrh/vulture/crush"
	"github.com/the-vorrh/vulture/gemini"
	"github.com/the-vorrh/vulture/opencode"
)

// homes makes vulture's home for each harness.
var homes = map[string]func(path string) vulture.Home{
	"claude": claude.At, "codex": codex.At, "crush": crush.At,
	"opencode": opencode.At, "gemini": gemini.At, "agy": agy.At,
}

// databases are the harnesses whose sessions share files, and so whose
// listing alone does not say whether one changed.
var databases = map[string]bool{
	"crush": true, "opencode": true, "agy": true,
}

// homeLister lists one harness home.
type homeLister struct {
	home Home
	// made keeps the sources of the last listing. Making one reads the
	// start of its transcript, which need not be done again for a session
	// the listing shows unchanged.
	made map[string]made
}

// made is a source and what the listing said when it was made.
type made struct {
	listing string
	listed  Listed
}

// newHomeLister lists the home.
func newHomeLister(h Home) *homeLister {
	return &homeLister{home: h, made: map[string]made{}}
}

// List lists the home's sessions. It gives all of them every time, which
// costs little for those that have not changed.
func (l *homeLister) List(ctx context.Context, _ bool) Listing {
	library, err := vulture.OpenHomes(homes[l.home.Harness](l.home.Path))
	if err != nil {
		return l.failed(err)
	}
	var listing Listing
	next := map[string]made{}
	request := &vulturev1.ListRequest{}
	for answer, err := range library.Sessions().List(ctx, request) {
		if err != nil {
			return l.failed(err)
		}
		session := answer.GetSession()
		at := session.GetPath() + "\x00" + session.GetId()
		next[at] = l.source(library, session, l.made[at])
		listing.Sources = append(listing.Sources, next[at].listed)
	}
	l.made = next
	return listing
}

// failed is the listing of a home that cannot be listed.
func (l *homeLister) failed(err error) Listing {
	failure := Failure{Origin: l.home.Path, Reason: err.Error()}
	return Listing{Failures: []Failure{failure}}
}

// source gives the source of a listed session, the same as before if the
// listing says it cannot have changed.
func (l *homeLister) source(
	library *vulture.Library, session *vulturev1.Session, before made,
) made {
	modified := session.GetModified().AsTime()
	said := fmt.Sprintf("%d %d %q %q", session.GetBytes(),
		modified.UnixNano(), session.GetTitle(),
		session.GetParentSession())
	if before.listing == said && !databases[l.home.Harness] {
		return before
	}
	source := sessions.Source(library, session, nil)
	return made{said, Listed{source, modified}}
}

// archiveLister lists the archive directories, all together.
type archiveLister struct {
	dirs []archive.Dir
	// seen tells the files of the last reading.
	seen [sha256.Size]byte
}

// List reads the archive, unless no file in it has changed.
func (l *archiveLister) List(_ context.Context, again bool) Listing {
	seen := l.files()
	if seen == l.seen && !again {
		return Listing{Same: true}
	}
	l.seen = seen
	return listed("archive", archive.ReadAll(l.dirs...))
}

// listed is what a reader of folders gives, its errors under its name.
func listed(origin string, from iter.Seq2[stream.Source, error]) Listing {
	var listing Listing
	for source, err := range from {
		if err != nil {
			f := Failure{Origin: origin, Reason: err.Error()}
			listing.Failures = append(listing.Failures, f)
			continue
		}
		found := Listed{Source: source}
		listing.Sources = append(listing.Sources, found)
	}
	return listing
}

// eventsLister lists the folders of events, all together.
type eventsLister struct {
	dirs []lines.Dir
	// seen tells the files of the last reading.
	seen [sha256.Size]byte
}

// newEventsLister lists the folders.
func newEventsLister(dirs []lines.Dir) *eventsLister {
	return &eventsLister{dirs: dirs}
}

// List reads the folders, unless no file in them has changed.
func (l *eventsLister) List(_ context.Context, again bool) Listing {
	var all []folder
	for _, d := range l.dirs {
		all = append(all, folder{d.Path, d.Platform})
	}
	seen := sight(all)
	if seen == l.seen && !again {
		return Listing{Same: true}
	}
	l.seen = seen
	return listed("events", lines.ReadAll(l.dirs...))
}

// sized tells a file's size, time of writing and mode.
func sized(info fs.FileInfo) string {
	return fmt.Sprintf("%d %d %v", info.Size(),
		info.ModTime().UnixNano(), info.Mode())
}

// files sums up the archive's files.
func (l *archiveLister) files() [sha256.Size]byte {
	var all []folder
	for _, d := range l.dirs {
		all = append(all, folder{d.Path, d.Name})
	}
	return sight(all)
}

// folder is a folder to watch, and what is said of it in the config.
type folder struct{ path, as string }

// sight sums up the names, sizes and times of the files in some folders, or
// why they cannot be had.
func sight(folders []folder) [sha256.Size]byte {
	var all []byte
	for _, dir := range folders {
		entries, err := os.ReadDir(dir.path)
		all = fmt.Appendf(all, "%q %q %v\n", dir.path, dir.as, err)
		for _, e := range entries {
			info, err := os.Stat(filepath.Join(dir.path, e.Name()))
			if err == nil {
				name, size := e.Name(), sized(info)
				all = fmt.Appendf(all, "%q %s\n", name, size)
			}
		}
	}
	return sha256.Sum256(all)
}

// newArchiveLister lists the directories.
func newArchiveLister(dirs []archive.Dir) *archiveLister {
	return &archiveLister{dirs: dirs}
}
