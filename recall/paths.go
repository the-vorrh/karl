package recall

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/store"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
)

// caller is what is kept of a call besides its note.
type caller struct {
	id int64
	// position is where it is in its session.
	position int64
	// tool numbers the tool's name.
	tool uint32
	// dir numbers the directory the call says it runs in, or is zero.
	dir uint32
	// moves says it goes elsewhere part way, so that what it names
	// without a whole path cannot be placed.
	moves bool
}

// stay is a directory a session was in, from a position on. There is one
// for each record that says so, which makes its size matter: a position
// and an id past four thousand million are not met.
type stay struct {
	position uint32
	// dir numbers it.
	dir uint32
	// id is the record that said so.
	id uint32
}

// numbering numbers strings, in the order they are first met.
type numbering struct {
	all     []string
	numbers map[string]uint32
}

// number gives a string its number.
func (t *numbering) number(s string) uint32 {
	n, ok := t.numbers[s]
	if !ok {
		// s may be a part of a large input, which must not be kept.
		s = strings.Clone(s)
		n = uint32Of(len(t.all))
		t.all = append(t.all, s)
		if t.numbers == nil {
			t.numbers = map[string]uint32{}
		}
		t.numbers[s] = n
	}
	return n
}

// What a caller, a path and one of its callers take beside their bytes.
const callerCost, pathCost, entryCost = 56, 128, 6

// actedOn marks a listed caller that acts on the path.
const actedOn = 1

// paths is which calls name which paths.
type paths struct {
	// written are the paths as calls write them.
	written numbering
	// ending lists those with each last part.
	ending map[string][]uint32
	// calls lists, for each path, an entry for each caller that names it:
	// the caller's number twice over, and one more if it acts on it.
	calls   [][]uint32
	callers []caller
	// tools and dirs are what callers and stays number. The first of
	// dirs is empty.
	tools, dirs numbering
	// held is about how many bytes the calls take.
	held int
	// stays has where each session has been, in order of position.
	stays map[int32][]stay
	// starts has where each session with a call was said to start.
	starts map[int32]uint32
}

// newPaths is an empty one.
func newPaths() *paths {
	p := &paths{ending: map[string][]uint32{},
		stays: map[int32][]stay{}, starts: map[int32]uint32{}}
	p.dirs.number("")
	return p
}

// add notes what a call names.
func (p *paths) add(s store.Stored, named spelling) {
	call := s.Event.GetCall()
	if len(named.met) == 0 {
		return
	}
	c := caller{id: s.ID, tool: p.tools.number(call.GetTool()),
		dir: p.dirs.number(named.dir), moves: named.moves}
	if len(s.Held) > 0 {
		c.position = homeHeld(s.Held).Position
	}
	p.held += callerCost
	at := uint32Of(len(p.callers))
	p.callers = append(p.callers, c)
	p.name(at, named)
}

// name lists a caller under each path it names, once, and says of each
// whether it acts on it.
func (p *paths) name(at uint32, named spelling) {
	for _, written := range slices.Sorted(maps.Keys(named.met)) {
		n := p.path(written)
		entry := at << 1
		if named.met[written]&isActed != 0 {
			entry |= actedOn
		}
		p.calls[n] = append(p.calls[n], entry)
		p.held += entryCost
	}
}

// path gives a path its number.
func (p *paths) path(written string) uint32 {
	n := p.written.number(written)
	if int(n) == len(p.calls) {
		p.calls = append(p.calls, nil)
		base := path.Base(p.written.all[n])
		p.ending[base] = append(p.ending[base], n)
		p.held += 2*len(written) + pathCost
	}
	return n
}

// move notes that a session was in a directory from a position on, as the
// record id says.
func (p *paths) move(
	session int32, position int64, dir string, id int64,
) {
	if dir == "" {
		return
	}
	stays := p.stays[session]
	at, found := slices.BinarySearchFunc(stays, position,
		func(s stay, position int64) int {
			return cmp.Compare(int64(s.position), position)
		})
	s := stay{held32(position), p.dirs.number(dir), held32(id)}
	if found {
		stays[at] = s
		return
	}
	p.stays[session] = slices.Insert(stays, at, s)
}

// where is the directory a call ran in, or empty when that is not known.
func (p *paths) where(c caller, session int32) string {
	if c.moves {
		return ""
	}
	if c.dir != 0 {
		return p.dirs.all[c.dir]
	}
	stays := p.stays[session]
	after, _ := slices.BinarySearchFunc(stays, c.position,
		func(s stay, position int64) int {
			at := int64(s.position)
			return cmp.Or(cmp.Compare(at, position), -1)
		})
	// Before it moved, a session is where it was said to start.
	if after == 0 {
		return p.dirs.all[p.starts[session]]
	}
	return p.dirs.all[stays[after-1].dir]
}

// place notes what an event says of files and directories, and of what was
// not read. A session starts where it is said to, until a record says it
// moved.
func (st *state) place(s store.Stored, named spelling) {
	if s.Event.HasFinding() {
		st.miss(s)
		return
	}
	if len(s.Held) == 0 {
		if s.Event.HasCall() {
			st.paths.add(s, named)
		}
		return
	}
	held := homeHeld(s.Held)
	session := st.number(held.Session.Key)
	switch s.Event.WhichOf() {
	case vulturev1.Event_Record_case:
		dir := s.Event.GetRecord().GetCwd()
		st.paths.move(session, held.Position, dir, s.ID)
	case vulturev1.Event_Call_case:
		dir := held.Session.About.GetCwd()
		st.paths.starts[session] = st.paths.dirs.number(dir)
		st.paths.add(s, named)
	}
}

// homeHeld is the hold by the session an event is counted in.
func homeHeld(held []store.Held) store.Held {
	key := home(held)
	i := slices.IndexFunc(held, func(h store.Held) bool {
		return h.Session.Key == key
	})
	return held[i]
}

// forget drops what a session was said to do by records it no longer holds,
// which held, lowest first, says.
func (p *paths) forget(session int32, held []int64) {
	left := slices.DeleteFunc(p.stays[session], func(s stay) bool {
		_, has := slices.BinarySearch(held, int64(s.id))
		return !has
	})
	p.stays[session] = left
}
