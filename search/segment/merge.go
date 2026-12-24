package segment

import (
	"bytes"
	"math"
	"slices"
)

// Merging makes one segment of several whose ids follow one another,
// leaving out the dead. It is how the number of segments stays small, and
// how what has changed since a segment was written is written into it.

// Gone is the new number of a document left out.
const Gone = math.MaxUint32

// pauseEvery is how many documents or keys are written between pauses.
const pauseEvery = 256

// Source is one segment to merge.
type Source struct {
	Seg *Segment
	// Dead says which documents, by number, are left out. It may be nil.
	Dead func(n int) bool
	// Fields gives the fields of a document that is kept, in place of
	// those it has. It may be nil.
	Fields func(n int, has []byte) []byte
}

// Numbers says what the documents of a source are numbered in the merged
// segment.
type Numbers struct {
	// Base is the new number of the source's first document, when none
	// is left out.
	Base uint32
	// Each is the new number of each old one, or Gone. It is nil when
	// none is left out.
	Each []uint32
}

// Of is the new number of the n-th document.
func (n Numbers) Of(old uint64) uint32 {
	switch {
	case n.Each == nil:
		return n.Base + Number32(old)
	case old >= uint64(len(n.Each)):
		panic(ErrDamaged)
	}
	return n.Each[old]
}

// Held is what one source has under a key.
type Held struct {
	// Value points into the source's map.
	Value []byte
	Numbers
}

// Join appends to dst the value of a key from what sources hold under it,
// in the order of the sources. Appending nothing leaves the key out.
type Join func(dst []byte, held []Held) []byte

// Merging is a merge to be made.
type Merging struct {
	Sources []Source
	// Joins has the Join of every dictionary of the sources.
	Joins map[string]Join
	// Pause is called now and then. An error from it ends the merge.
	Pause func() error
}

// merger is a merge being made.
type merger struct {
	Merging
	w *Writer
	// numbers are each source's, once the documents are written.
	numbers []Numbers
	// since counts what has been written since the last pause.
	since int
}

// Merge writes the merged segment at path. It is nil when every document
// of the sources is dead.
func Merge(path string, m Merging, sync Syncer) (s *Segment, err error) {
	if m.live() == 0 {
		return nil, nil
	}
	from, err := m.streams()
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, src := range from {
			src.Seg.Release()
		}
	}()
	m.Sources = from
	w, err := Create(path, from[0].Seg.Width(), sync)
	if err != nil {
		return nil, err
	}
	uncached(w.file)
	g := &merger{Merging: m, w: w}
	err = Guard(g.write)
	if err != nil {
		if aborted := w.Abort(); aborted != nil {
			return nil, aborted
		}
		return nil, err
	}
	return w.Finish()
}

// streams are the sources read from their files rather than their maps.
func (m Merging) streams() ([]Source, error) {
	var all []Source
	for _, src := range m.Sources {
		s, err := openStream(src.Seg.Path())
		if err != nil {
			for _, opened := range all {
				opened.Seg.Release()
			}
			return nil, err
		}
		src.Seg = s
		all = append(all, src)
	}
	return all, nil
}

// live counts the documents kept.
func (m Merging) live() int {
	n := 0
	for _, src := range m.Sources {
		for i := range src.Seg.Len() {
			if src.Dead == nil || !src.Dead(i) {
				n++
			}
		}
	}
	return n
}

// write puts the documents and then the dictionaries in the new segment.
func (g *merger) write() error {
	next := uint32(0)
	for _, src := range g.Sources {
		n, err := g.documents(src, next)
		if err != nil {
			return err
		}
		g.numbers = append(g.numbers, n)
		next = n.after(next, src.Seg.Len())
	}
	for _, name := range g.names() {
		if err := g.dictionary(name); err != nil {
			return err
		}
	}
	return nil
}

// after is the number that follows those of a source of length documents.
func (n Numbers) after(base uint32, length int) uint32 {
	if n.Each == nil {
		return base + Count32(length)
	}
	for _, to := range n.Each {
		if to != Gone {
			base++
		}
	}
	return base
}

// documents writes those of a source that are kept, from number next.
func (g *merger) documents(src Source, next uint32) (Numbers, error) {
	n := Numbers{Base: next}
	for i := range src.Seg.Len() {
		if err := g.pause(); err != nil {
			return n, err
		}
		if src.Dead != nil && src.Dead(i) {
			n.leave(i, src.Seg.Len())
			continue
		}
		if n.Each != nil {
			n.Each[i] = next
		}
		next++
		id, words, fields := src.Seg.Doc(i)
		if src.Fields != nil {
			fields = src.Fields(i, fields)
		}
		g.w.Doc(id, words, fields)
	}
	return n, nil
}

// leave marks the i-th of length documents as left out. Until one is, the
// numbers follow from the first.
func (n *Numbers) leave(i, length int) {
	if n.Each == nil {
		n.Each = make([]uint32, length)
		for j := range i {
			n.Each[j] = n.Base + uint32(j)
		}
	}
	n.Each[i] = Gone
}

// pause calls Pause once in a while.
func (g *merger) pause() error {
	if g.since++; g.since < pauseEvery || g.Pause == nil {
		return nil
	}
	g.since = 0
	return g.Pause()
}

// names are the dictionaries of any source.
func (g *merger) names() []string {
	var names []string
	for _, src := range g.Sources {
		names = append(names, src.Seg.Dicts()...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// dictionary writes one dictionary: the keys of all the sources in order,
// each with what Join makes of their values.
func (g *merger) dictionary(name string) error {
	join, ok := g.Joins[name]
	if !ok {
		return ErrDamaged
	}
	walks := make([]Entries, len(g.Sources))
	on := make([]bool, len(g.Sources))
	for i, src := range g.Sources {
		walks[i] = src.Seg.Dict(name).All()
		on[i] = walks[i].Next()
	}
	g.w.Dict(name)
	var held []Held
	var key, value []byte
	for {
		if err := g.pause(); err != nil {
			return err
		}
		var found bool
		if key, found = least(key[:0], walks, on); !found {
			return nil
		}
		held = held[:0]
		for i := range walks {
			if on[i] && bytes.Equal(walks[i].Key, key) {
				held = append(held,
					Held{walks[i].Value, g.numbers[i]})
				on[i] = walks[i].Next()
			}
		}
		if value = join(value[:0], held); len(value) > 0 {
			g.w.Add(key, value)
		}
	}
}

// least appends to key the least of those the walks are on, if any is.
func least(key []byte, walks []Entries, on []bool) ([]byte, bool) {
	var low []byte
	found := false
	for i := range walks {
		if on[i] && (!found || bytes.Compare(walks[i].Key, low) < 0) {
			low, found = walks[i].Key, true
		}
	}
	return append(key, low...), found
}
