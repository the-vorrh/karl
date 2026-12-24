package recall

import (
	"errors"
	"math"
	"slices"
)

// A walk keeps where each moment's best match is, in one word. The documents
// of all the parts are numbered in one run, part after part, so that however
// many parts there are, only their documents together are bounded.

// errCrowded says there are more documents than a word can place.
var errCrowded = errors.New("recall: too many documents to answer from")

// places is the number the first document of each part has.
type places []uint32

// runOf numbers parts of these many documents, in order. The last may
// still grow, as memory does, and its length need not be said.
func runOf(lengths []int) (places, error) {
	var all places
	total := uint64(0)
	for _, n := range lengths {
		if total > math.MaxUint32 {
			return nil, errCrowded
		}
		all = append(all, uint32(total))
		total += length(n)
	}
	return all, nil
}

// of is the place of the n-th document of a part.
func (p places) of(part, n int) (uint32, error) {
	at := uint64(p[part]) + uint64(max(n, 0))
	if at > math.MaxUint32 {
		return 0, errCrowded
	}
	return uint32(at), nil
}

// find gives the part of a place, and the document's number there.
func (p places) find(at uint32) (part, n int) {
	part, found := slices.BinarySearch(p, at)
	if !found {
		part--
	}
	// A part of no documents has the start of the next.
	for part+1 < len(p) && p[part+1] == at {
		part++
	}
	return part, int(at - p[part])
}
