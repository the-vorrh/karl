package sessions

import (
	"context"
	"io"
	"maps"
	"slices"
)

// marks are what karl keeps of a transcript's past for one harness: the
// lines vulture must see again, and how to choose more.
type marks interface {
	// keep takes a new whole line, and returns what to index it under.
	keep(at spot, line []byte) []int64
	// ask notes what a new line looks up.
	ask(want *wanted, line []byte)
	// lay gives the lines to hand vulture before the new part.
	lay(ctx context.Context, from *finder, want *wanted) ([]piece, error)
	// refs are what a line read back is indexed under.
	refs(line []byte) []int64
	// spots are the lines the marks themselves name.
	spots() []*spot
	// resumes reports whether the marks can be read on from.
	resumes() bool
}

// wanted is what the new lines of a transcript look up.
type wanted struct {
	// refs are ids, and stamps the times of turns, which can be copies.
	refs, stamps map[int64]bool
	// compacted says the new part has a compaction of its own.
	compacted bool
}

// marksFor gives a state's marks for its harness, making them if new.
func (of *saved) marksFor(platform string) marks {
	if platform == codex {
		if of.Codex == nil {
			of.Codex = &codexMarks{}
		}
		return of.Codex
	}
	if of.Claude == nil {
		of.Claude = &claudeMarks{}
	}
	return of.Claude
}

// sumAll hashes the lines the marks name that are not yet hashed.
func sumAll(of marks, file io.ReaderAt) error {
	for _, at := range of.spots() {
		if at.Sum != nil {
			continue
		}
		hashed, err := summed(file, *at)
		if err != nil {
			return err
		}
		*at = hashed
	}
	return nil
}

// inOrder gives the chosen lines as they were written.
func inOrder(chosen map[int64]spot) []piece {
	var made []piece
	for _, line := range slices.Sorted(maps.Keys(chosen)) {
		made = append(made, piece{at: chosen[line]})
	}
	return made
}
