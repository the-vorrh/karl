package recall

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/search"
	"github.com/the-vorrh/karl/search/segment"
)

// The index is a folder of segments and the manifest that names them. A
// rebuild has a manifest of its own until it is whole, so that the index it
// replaces stays usable to others.
const (
	manifestName = "MANIFEST"
	buildName    = "BUILD"
)

// oldMagic begins the single file that was the index before it was a
// folder.
const oldMagic = "KRCL"

// errForeign says something not of karl's making is where the index goes.
var errForeign = errors.New("recall: not karl's index, and left as it is; " +
	"move it away")

// folder makes the folder the index is in. An old index file in its place
// is removed, with what its writers left, and built again.
func (r *Recall) folder() error {
	info, err := os.Lstat(r.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case info.IsDir():
		return nil
	default:
		if err := r.discard(); err != nil {
			return err
		}
	}
	return os.MkdirAll(r.path, 0o700)
}

// discard removes an old index file, known by how it begins.
func (r *Recall) discard() (err error) {
	f, err := os.Open(r.path)
	if err != nil {
		return err
	}
	head := make([]byte, len(oldMagic))
	_, short := io.ReadFull(f, head)
	if err := f.Close(); err != nil {
		return err
	}
	if short != nil || string(head) != oldMagic {
		return fmt.Errorf("%w: %s", errForeign, r.path)
	}
	dir, base := filepath.Dir(r.path), filepath.Base(r.path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if name == base || name == base+".build" ||
			strings.HasPrefix(name, base+".tmp-") ||
			strings.HasPrefix(name, base+".build.tmp-") {
			err := os.Remove(filepath.Join(dir, name))
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// numberOf is the number in a segment's file name, or zero.
func numberOf(name string) uint64 {
	n, err := strconv.ParseUint(strings.TrimSuffix(name,
		filepath.Ext(name)), 16, 64)
	if err != nil {
		return 0
	}
	return n
}

// unused counts past every segment in the folder, so that no name is taken
// twice.
func (r *Recall) unused() {
	entries, err := os.ReadDir(r.path)
	if err != nil {
		return
	}
	for _, e := range entries {
		if n := numberOf(e.Name()); n > r.made.Load() {
			r.made.Store(n)
		}
	}
}

// load reads the index a manifest names, and the manifest's count. A
// segment that cannot be used is left out, and its ids noted to be read
// again.
func (r *Recall) load(
	ctx context.Context, name string,
) (st *state, seq uint64, err error) {
	m, err := segment.Load(filepath.Join(r.path, name))
	if err != nil {
		return nil, 0, err
	}
	st, lefts, err := decode(m.State, len(m.Segments))
	if err != nil {
		return nil, 0, err
	}
	defer measure.Stage(ctx, "segments")()
	for i, file := range m.Segments {
		p, err := r.opened(ctx, filepath.Join(r.path, file), lefts[i])
		if ctx.Err() != nil {
			st.retire()
			return nil, 0, ctx.Err()
		}
		if err == nil {
			if err = p.fits(st); err != nil {
				p.release()
			}
		}
		if err != nil {
			st.holes = append(st.holes, lefts[i].span)
			continue
		}
		st.pieces = append(st.pieces, p)
	}
	return st, m.Seq, nil
}

// fits refuses a segment whose documents point at a session, a set, a tool
// or a directory that the state has not, which would otherwise be met only
// by the search that follows one. It only glances at them, so that damage
// done to them later is still found when they are read.
func (p *piece) fits(st *state) error {
	sessions, sets := len(st.sessions), len(st.roster.sets)
	tools, dirs := max(len(st.paths.tools.all), 1), len(st.paths.dirs.all)
	return segment.Guard(func() error {
		for i := range p.segment().Len() {
			fields := p.segment().Glance(i)
			n, c := decodeNote(fields), decodeCall(0, fields)
			if n.session < -1 || int(n.session) >= sessions ||
				n.held < 0 || int(n.held) >= sets ||
				int64(c.tool) >= int64(tools) ||
				int64(c.dir) >= int64(dirs) {
				return segment.ErrDamaged
			}
		}
		return nil
	})
}

// opened reads and checks a segment, and takes up what has become of its
// documents.
func (r *Recall) opened(
	ctx context.Context, path string, l left,
) (*piece, error) {
	s, err := segment.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	p, err := newPiece(s)
	if err == nil && !p.takes(l) {
		err = segment.ErrDamaged
	}
	if err != nil {
		s.Release()
		return nil, err
	}
	return p, nil
}

// takes sets what has become of the documents, if it can be of this
// segment.
func (p *piece) takes(l left) bool {
	count := p.segment().Len()
	outside := func(n int) bool { return n < 0 || n >= count }
	if p.first != l.first || p.last != l.last ||
		slices.ContainsFunc(l.dead, outside) {
		return false
	}
	for n := range l.changed {
		if outside(n) {
			return false
		}
	}
	p.changed = l.changed
	if len(l.dead) > 0 {
		p.part = p.part.Without(l.dead...)
	}
	return true
}

// write writes what is in memory to a segment.
func (r *Recall) write(st *state) (*piece, error) {
	name := segment.Name(r.made.Add(1))
	w, err := segment.Create(filepath.Join(r.path, name), fieldsSize,
		r.syncer)
	if err != nil {
		return nil, err
	}
	calls := st.paths.byID()
	err = st.index.Write(w, func(id int64) []byte {
		return fields(st.docs[id], calls[id])
	})
	if err != nil {
		return nil, errors.Join(err, w.Abort())
	}
	ids := slices.Sorted(maps.Keys(st.docs))
	st.paths.write(w, func(id int64) (int, bool) {
		return slices.BinarySearch(ids, id)
	})
	s, err := w.Finish()
	if err != nil {
		return nil, err
	}
	return newPiece(s)
}

// flush writes what is in memory to a segment, if anything is, and then the
// manifest.
func (r *Recall) flush(ctx context.Context, p *pass) error {
	st := p.st
	if st.index.Len() > 0 {
		done := measure.Stage(ctx, "flush")
		made, err := r.write(st)
		done()
		if err != nil {
			return err
		}
		r.taken(st, made)
		measure.Add(ctx, "flushes", 1)
		measure.Add(ctx, "flushed-bytes", made.size())
	}
	return r.commit(p)
}

// taken puts a segment just written of memory in its place, and empties the
// memory.
func (r *Recall) taken(st *state, made *piece) {
	r.mu.Lock()
	defer r.mu.Unlock()
	before := func(p *piece, id int64) int {
		return cmp.Compare(p.first, id)
	}
	at, _ := slices.BinarySearchFunc(st.pieces, made.first, before)
	st.pieces = slices.Insert(st.pieces, at, made)
	st.index, st.docs = search.New(), map[int64]note{}
	st.paths.restart()
}

// commit writes the manifest of a state whose memory is empty. None is
// written while ids are still to be read again, lest they be forgotten.
func (r *Recall) commit(p *pass) error {
	st := p.st
	if len(st.holes) > 0 {
		return nil
	}
	m := segment.Manifest{Seq: r.seq + 1,
		State: encode(st, r.kept+r.kept/8)}
	for _, piece := range st.pieces {
		name := filepath.Base(piece.segment().Path())
		m.Segments = append(m.Segments, name)
	}
	path := filepath.Join(r.path, p.name)
	if err := segment.Commit(path, m, r.syncer); err != nil {
		return err
	}
	r.seq, st.unsaved, r.savedAt = m.Seq, 0, r.now()
	r.kept, r.stamped = len(m.State), r.stamp()
	r.measured(st)
	return r.sweep(p.name, m)
}

// sweep removes the segments that neither manifest names.
func (r *Recall) sweep(wrote string, m segment.Manifest) error {
	keep := []segment.Manifest{m}
	other := manifestName
	if wrote == manifestName {
		other = buildName
	}
	o, err := segment.Load(filepath.Join(r.path, other))
	if err == nil {
		keep = append(keep, o)
	}
	return segment.Sweep(r.path, keep...)
}

// measured notes the bytes the index has on the disk.
func (r *Recall) measured(st *state) {
	n := int64(0)
	for _, p := range st.pieces {
		n += p.size()
	}
	info, err := os.Stat(filepath.Join(r.path, manifestName))
	if err == nil {
		n += info.Size()
	}
	r.bytes.Store(n)
	r.segments.Store(int64(len(st.pieces)))
}

// Segments is how many segments the index is in, as of the last write.
func (r *Recall) Segments() int64 { return r.segments.Load() }

// Bytes is the size of the index on the disk, as of the last write of it.
// It may be asked at any time, and costs nothing.
func (r *Recall) Bytes() int64 { return r.bytes.Load() }

// adopt takes up what another process wrote since this one last read or
// wrote the manifest.
func (r *Recall) adopt(ctx context.Context) error {
	// A manifest as it was last read or written need not be read.
	now := r.stamp()
	if now == r.stamped {
		return ctx.Err()
	}
	m, err := segment.Load(filepath.Join(r.path, manifestName))
	if err != nil || m.Seq <= r.seq {
		r.stamped = now
		return ctx.Err()
	}
	st, seq, err := r.load(ctx, manifestName)
	if err != nil {
		return ctx.Err()
	}
	r.seq, r.stamped = seq, r.stamp()
	r.unused()
	r.publish(st)
	return nil
}

// stamp tells one writing of the manifest from another.
type stamp struct {
	at   time.Time
	size int64
}

// stamp is that of the manifest now, or of none.
func (r *Recall) stamp() stamp {
	info, err := os.Stat(filepath.Join(r.path, manifestName))
	if err != nil {
		return stamp{}
	}
	return stamp{info.ModTime(), info.Size()}
}

// resumed is the state a rebuild cut short left, or an empty one.
func (r *Recall) resumed(ctx context.Context) (*state, error) {
	st, seq, err := r.load(ctx, buildName)
	if err != nil {
		return newState(0), ctx.Err()
	}
	sound, err := r.sound(ctx, st)
	if err != nil || !sound {
		st.retire()
		return newState(0), err
	}
	r.seq = max(r.seq, seq)
	return st, nil
}

// lock takes the writer's lock if it is free, without waiting. The system
// lets go of it if the process dies.
func lock(path string) (release func(), held bool, err error) {
	// #nosec G304 -- the index's own lock, where the config puts karl
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	release = func() { letGo(f) }
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return release, false, nil
	}
	if err != nil {
		release()
		return nil, false, err
	}
	return release, true, nil
}

// letGo unlocks a lock file and closes it. Closing alone is not enough: a
// program being started has a copy of each open file until it runs, and the
// lock is held for as long as any copy is open. The next to ask would then
// be told that another process writes the index.
func letGo(f *os.File) {
	// #nosec G115 -- a descriptor is a small number
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

// tidy removes what a writer that stopped left unnamed: what neither
// manifest names and this index does not hold. Only the writer may.
func (r *Recall) tidy() {
	var held segment.Manifest
	for _, p := range r.current().pieces {
		name := filepath.Base(p.segment().Path())
		held.Segments = append(held.Segments, name)
	}
	keep := []segment.Manifest{held}
	for _, name := range []string{manifestName, buildName} {
		m, err := segment.Load(filepath.Join(r.path, name))
		if err == nil {
			keep = append(keep, m)
		}
	}
	// What cannot be removed now is tried again at the next follow.
	_ = segment.Sweep(r.path, keep...)
}
