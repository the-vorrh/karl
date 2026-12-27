package lines

// Listing the folders: each file's session, and the hash of its bytes.

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"strings"

	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// Dir is a folder of conversations, and the platform they happened on.
type Dir struct{ Platform, Path string }

// stampForm goes up when the same files would be read differently, so that
// what is already stored is read again.
const stampForm = 1

// file is one conversation's file, as listed.
type file struct {
	platform, path string
	about          *vulturev1.Session
	sum            [sha256.Size]byte
}

// key is the session's key.
func (f file) key() string { return f.platform + ":" + f.about.GetId() }

// listing gathers the files of every folder, one for each conversation.
type listing struct {
	order []string
	held  map[string]file
	yield func(stream.Source, error) bool
	// stopped says the caller wants no more.
	stopped bool
}

// ReadAll yields one source for each conversation in the folders, after an
// error for each file or folder that cannot be read. Of two files holding
// one conversation, the later listed is read, folders in the order given,
// and the other is said.
func ReadAll(dirs ...Dir) iter.Seq2[stream.Source, error] {
	return func(yield func(stream.Source, error) bool) {
		l := &listing{held: map[string]file{}, yield: yield}
		for _, dir := range dirs {
			l.folder(dir)
		}
		for _, key := range l.order {
			if l.stopped || !yield(l.held[key].source(), nil) {
				return
			}
		}
	}
}

// fail passes an error on, unless the caller has had enough.
func (l *listing) fail(err error) {
	l.stopped = l.stopped || !l.yield(stream.Source{}, err)
}

// folder lists one folder, in the order of its names.
func (l *listing) folder(dir Dir) {
	path, err := filepath.Abs(dir.Path)
	var entries []os.DirEntry
	if err == nil {
		entries, err = os.ReadDir(path)
	}
	if err != nil {
		l.fail(fmt.Errorf("lines: %w", err))
		return
	}
	for _, e := range entries {
		if l.stopped {
			return
		}
		if strings.HasSuffix(e.Name(), ".jsonl") {
			l.add(dir.Platform, filepath.Join(path, e.Name()))
		}
	}
}

// add looks at one file and keeps it.
func (l *listing) add(platform, path string) {
	f, err := look(platform, path)
	if err != nil {
		l.fail(err)
		return
	}
	before, twice := l.held[f.key()]
	if !twice {
		l.order = append(l.order, f.key())
	}
	l.held[f.key()] = f
	if twice {
		const same = "lines: %s: the same conversation as %s, which " +
			"is read instead"
		l.fail(fmt.Errorf(same, before.path, path))
	}
}

// look reads a file's session and hashes the whole of it.
func look(platform, path string) (file, error) {
	// #nosec G304 -- a file listed in a folder the config names
	from, err := os.Open(path)
	if err != nil {
		return file{}, fmt.Errorf("lines: %w", err)
	}
	defer from.Close()
	sum := sha256.New()
	r := &reader{path: path, in: bufio.NewReader(io.TeeReader(from, sum))}
	about, err := r.session()
	if err != nil {
		return file{}, err
	}
	if _, err := io.Copy(io.Discard, r.in); err != nil {
		return file{}, fmt.Errorf("lines: %w", err)
	}
	f := file{platform: platform, path: path, about: about}
	sum.Sum(f.sum[:0])
	return f, nil
}

// source is the conversation as a stream.
func (f file) source() stream.Source {
	account := &stream.Account{}
	items := func(yield func(stream.Item, error) bool) {
		f.items(account, yield)
	}
	return stream.Source{
		Account: func() stream.Account { return *account },
		Session: stream.Session{Key: f.key(), Platform: f.platform,
			About: f.about},
		Stamp: fmt.Sprintf("lines %d %x", stampForm, f.sum),
		Whole: true, Items: items,
	}
}
