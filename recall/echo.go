package recall

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"slices"
	"time"
)

// alsoMost is how many other places a repeated thing is given.
const alsoMost = 4

// Said is another place the same thing was said.
type Said struct {
	// ID is the store's number for the event.
	ID int64
	// Ref names it for good.
	Ref string
	// Time is when, or zero.
	Time time.Time
}

// echoes fills in the other events that say exactly what this one does,
// among the matches of the moments it stands for, newest first.
func (f *Found) echoes(group []moment) {
	words := group[0][0].note.words
	var others []member
	for _, m := range group {
		for _, x := range m {
			if x.id != f.ID && x.note.words == words {
				others = append(others, x)
			}
		}
	}
	slices.SortFunc(others, func(a, z member) int {
		return cmp.Or(cmp.Compare(z.note.at, a.note.at),
			bytes.Compare(a.note.ref[:], z.note.ref[:]))
	})
	for _, x := range others[:min(len(others), alsoMost)] {
		f.Also = append(f.Also, x.note.said(x.id))
	}
	f.More = len(others) - len(f.Also)
}

// said is a note as another place something was said.
func (n note) said(id int64) Said {
	s := Said{ID: id, Ref: hex.EncodeToString(n.ref[:])}
	if n.at != untimed {
		s.Time = time.UnixMicro(n.at).UTC()
	}
	return s
}
