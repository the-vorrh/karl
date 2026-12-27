// Package archive reads conversations kept as files and gives each as a
// stream of vulture's events. They are in keel's layout, markdown files
// named NN-window.md. Files from live sessions share the directory and
// yield nothing: another package reads their transcripts.
//
// A turn starts at a line that is exactly "### ", a stamp, two spaces and a
// speaker, as the importer spells it. One ambiguity remains: a message that
// itself holds such a line is read as two turns, because the format does
// not escape it.
//
// A turn's key is made of what was said, when and by whom, not where it
// sits. The store takes a key to name one event for good, so a changed turn
// needs a new key and an unchanged one must keep its own.
//
// Several directories may each hold a copy of a conversation, as two
// imports do. Their turns are given once each: turns alike in time, speaker
// and words are one, unless a single copy repeats them. A turn that one
// copy removed on purpose looks the same as one it lacks, so it is kept.
//
// Turns keep the order each copy has them in. Where the copies leave it
// open, the earlier comes first. A cite is the conversation's id and the
// line in the file the turn was read from.
//
// Each source is Whole, and its stamp is made from the paths and bytes of
// its files and the names of the agent, so any change is read again. All the
// directories must be read together: a copy read alone replaces the rest.
// Origin stays empty, since the copies are one source.
//
// All errors in the files come before any source. A conversation with a file
// that cannot be read is left out whole, since the store would take a
// shorter one as the truth. Items fails only if a file is not as it was.
//
// Listing keeps of a conversation its files and their hashes, and reading
// its items keeps where each turn's words are, never all the words at once.
package archive

import (
	"cmp"
	"fmt"
	"iter"
	"os"
	"regexp"
	"slices"
	"strconv"

	"github.com/the-vorrh/karl/stream"
)

// fileName picks out keel's window files and captures their number.
var fileName = regexp.MustCompile(`^(\d{2,})-window\.md$`)

// Dir is a directory of imported files, and what its agent is called, or
// empty.
type Dir struct {
	Path, Name string
}

// numbered is one file and the number in its name.
type numbered struct {
	number int
	name   string
}

// Read is ReadAll of one directory.
func Read(dir, name string) iter.Seq2[stream.Source, error] {
	return ReadAll(Dir{Path: dir, Name: name})
}

// ReadAll yields one source for each imported conversation in the
// directories. Every file is read first, and the errors are yielded first.
// Of two names for one agent, that of the directory given later holds, and
// so for two titles; a title that loses is not kept.
//
// A directory that cannot be listed, or a file that does not say which
// conversation it holds, could be part of any conversation, so while there
// is one, no source is yielded at all. So too for one of several that holds
// no window files, which is likelier unmounted or moved than empty.
func ReadAll(dirs ...Dir) iter.Seq2[stream.Source, error] {
	return func(yield func(stream.Source, error) bool) {
		found, errs := gather(dirs)
		for _, err := range errs {
			if !yield(stream.Source{}, err) {
				return
			}
		}
		for _, c := range found {
			if !yield(c.source(), nil) {
				return
			}
		}
	}
}

// list names the window files in dir, ordered by number rather than by
// spelling, so that 100 comes after 99.
func list(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("archive: %w", err)
	}
	var found []numbered
	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, fmt.Errorf("archive: %s: %w", e.Name(), err)
		}
		found = append(found, numbered{n, e.Name()})
	}
	return sorted(found), nil
}

// sorted returns the names in number order. The sort is stable, so two
// spellings of one number stay in the order of their names.
func sorted(found []numbered) []string {
	slices.SortStableFunc(found, func(a, b numbered) int {
		return cmp.Compare(a.number, b.number)
	})
	names := make([]string, len(found))
	for i, f := range found {
		names[i] = f.name
	}
	return names
}
