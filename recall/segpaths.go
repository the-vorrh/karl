package recall

import (
	"cmp"
	"encoding/binary"
	"path"
	"slices"
	"strings"

	"github.com/the-vorrh/karl/search/segment"
)

// A segment keeps the paths its calls name in a dictionary: under the last
// part of a path, a zero, and the path as written, an entry for each call
// that names it. An entry is the call's document number twice over, and one
// more if it acts on the path; each is kept as the step from the last.

// pathsName names the dictionary of paths.
const pathsName = "paths"

// pathKey is what a written path is listed under.
func pathKey(written string) []byte {
	return []byte(path.Base(written) + "\x00" + written)
}

// restart forgets the calls, and keeps what is for all the index.
func (p *paths) restart() {
	p.written, p.ending = numbering{}, map[string][]uint32{}
	p.calls, p.callers, p.held = nil, nil, 0
}

// byID are the callers by their events' ids.
func (p *paths) byID() map[int64]caller {
	all := make(map[int64]caller, len(p.callers))
	for _, c := range p.callers {
		all[c.id] = c
	}
	return all
}

// write writes the dictionary of the calls, whose documents number gives.
// A call no longer a document is left out.
func (p *paths) write(
	w *segment.Writer, number func(id int64) (int, bool),
) {
	w.Dict(pathsName)
	keys := make([][]byte, len(p.written.all))
	order := make([]int, len(keys))
	for n, written := range p.written.all {
		keys[n], order[n] = pathKey(written), n
	}
	slices.SortFunc(order, func(a, z int) int {
		return slices.Compare(keys[a], keys[z])
	})
	var entries []uint64
	var value []byte
	for _, n := range order {
		entries = entries[:0]
		for _, entry := range p.calls[n] {
			c := p.callers[entry>>1]
			if at, ok := number(c.id); ok && at >= 0 {
				of := uint64(at)<<1 | uint64(entry&actedOn)
				entries = append(entries, of)
			}
		}
		// A call read again is listed after those read since.
		slices.Sort(entries)
		if value = appendSteps(value[:0], entries); len(value) > 0 {
			w.Add(keys[n], value)
		}
	}
}

// appendSteps appends rising numbers as the steps from one to the next.
func appendSteps(b []byte, rising []uint64) []byte {
	from := uint64(0)
	for _, n := range rising {
		b = binary.AppendUvarint(b, n-from)
		from = n
	}
	return b
}

// steps gives each of the numbers appendSteps wrote. A list that cannot be
// read is damage, which segment.Guard makes an error of.
func steps(b []byte, each func(n uint64)) {
	at := uint64(0)
	for len(b) > 0 {
		step, n := binary.Uvarint(b)
		if n <= 0 {
			panic(segment.ErrDamaged)
		}
		at, b = at+step, b[n:]
		each(at)
	}
}

// joinPaths joins the calls that name one path, segment after segment,
// under their new numbers.
func joinPaths(dst []byte, held []segment.Held) []byte {
	var entries []uint64
	for _, h := range held {
		steps(h.Value, func(entry uint64) {
			if at := h.Of(entry >> 1); at != segment.Gone {
				of := uint64(at)<<1 | entry&actedOn
				entries = append(entries, of)
			}
		})
	}
	return appendSteps(dst, entries)
}

// namedBy is a call that names a path as written.
type namedBy struct {
	id    int64
	acted bool
}

// namings are the calls of the whole index that name paths ending as one
// does, by the path as written, and what each call is.
type namings struct {
	written map[string][]namedBy
	callers map[int64]placedCall
}

// placedCall is a call with the session it is counted in.
type placedCall struct {
	caller
	note note
}

// named finds the namings of paths whose last part is base.
func (st *state) named(base string) namings {
	all := namings{map[string][]namedBy{}, map[int64]placedCall{}}
	for _, p := range st.pieces {
		st.namedIn(p, base, &all)
	}
	mine := st.paths.byID()
	for _, n := range st.paths.ending[base] {
		written := st.paths.written.all[n]
		for _, entry := range st.paths.calls[n] {
			c := st.paths.callers[entry>>1]
			if d, ok := st.docs[c.id]; ok {
				all.add(written, entry&actedOn != 0,
					placedCall{mine[c.id], d})
			}
		}
	}
	return all
}

// add notes one naming.
func (all namings) add(written string, acted bool, c placedCall) {
	all.written[written] = append(all.written[written],
		namedBy{c.id, acted})
	all.callers[c.id] = c
}

// namedIn adds the namings of one segment.
func (st *state) namedIn(p *piece, base string, all *namings) {
	from := []byte(base + "\x00")
	s := p.segment()
	e := s.Dict(pathsName).From(from)
	for e.Next() && strings.HasPrefix(string(e.Key), string(from)) {
		written := string(e.Key[len(from):])
		steps(e.Value, func(entry uint64) {
			n := int(entry >> 1)
			if n >= s.Len() {
				panic(segment.ErrDamaged)
			}
			if p.part.Dead(n) {
				return
			}
			id, _, fields := s.Doc(n)
			c := placedCall{decodeCall(id, fields), p.note(n)}
			all.add(written, entry&1 != 0, c)
		})
	}
}

// inOrder are the paths as written, those first named first, and of those
// one call names, in order. Each path's namings are put in order too.
func (all namings) inOrder() []string {
	paths := make([]string, 0, len(all.written))
	for written, namings := range all.written {
		slices.SortFunc(namings, func(a, z namedBy) int {
			return cmp.Compare(a.id, z.id)
		})
		paths = append(paths, written)
	}
	slices.SortFunc(paths, func(a, z string) int {
		x, y := all.written[a][0].id, all.written[z][0].id
		if x != y {
			return cmp.Compare(x, y)
		}
		return strings.Compare(a, z)
	})
	return paths
}
