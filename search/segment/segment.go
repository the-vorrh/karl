package segment

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"runtime/debug"
	"slices"
	"sync/atomic"
	"syscall"
)

// Segment is one file of an index, mapped. It is safe for concurrent
// reading.
type Segment struct {
	path string
	// data is the map of the whole file. A segment that is streamed
	// has none, and holds its file and the runs of it last read.
	data  []byte
	file  *os.File
	held  []window
	clock int
	size  int
	// covered is how much of it the sums are of, sums are those, and
	// checked has a bit for each chunk found to match.
	covered int
	sums    []byte
	checked []atomic.Uint64
	// docsAt is where the documents are, width the size of a document's
	// fields, count how many there are and words their words.
	docsAt, width, count int
	words                uint64
	// dicts are the dictionaries, by name.
	dicts map[string]Dict
	// refs counts the holders, and last is run once all have let go.
	refs atomic.Int32
	last atomic.Pointer[func()]
}

// Open maps the file at path, having checked what says where its parts
// are. The rest is checked as it is read. The caller holds it, and must
// Release it.
func Open(ctx context.Context, path string) (s *Segment, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// #nosec G304 -- an index's own file, under the folder karl is given
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() < int64(headSize+footSize) {
		return nil, fmt.Errorf("segment: %s: %w", path, ErrDamaged)
	}
	return mapped(path, f, int(info.Size()))
}

// mapped maps a file and reads where its parts are.
func mapped(path string, f *os.File, size int) (*Segment, error) {
	data, err := syscall.Mmap(int(f.Fd()), 0, size,
		syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("segment: map %s: %w", path, err)
	}
	s := &Segment{path: path, data: data, size: size}
	s.refs.Store(1)
	if err := Guard(s.parse); err != nil {
		s.Release()
		return nil, fmt.Errorf("segment: %s: %w", path, err)
	}
	return s, nil
}

// parse checks the foot, the table and the sums, and reads the parts.
func (s *Segment) parse() error {
	foot := s.size - footSize
	end := s.raw(foot, s.size)
	at, sums := IntOf(order.Uint64(end)), IntOf(order.Uint64(end[8:]))
	s.words = order.Uint64(end[16:])
	if at < headSize || at > sums || sums > foot ||
		foot-sums != 4*chunks(at) ||
		string(end[footSize-len(tail):]) != tail {
		return ErrDamaged
	}
	sealed := s.raw(at, s.size-len(tail))
	seal := len(sealed) - 4
	if crc32.Checksum(sealed[:seal], castagnoli) !=
		order.Uint32(sealed[seal:]) {
		return ErrDamaged
	}
	s.covered, s.sums = at, sealed[sums-at:foot-at]
	s.checked = make([]atomic.Uint64, (chunks(s.covered)+63)/64)
	sections, err := decodeTable(sealed[:sums-at], s.covered)
	if err != nil {
		return err
	}
	return s.parts(sections)
}

// parts reads the head and readies the documents and the dictionaries.
func (s *Segment) parts(sections map[string]section) error {
	head := s.read(0, headSize)
	if string(head[:len(magic)]) != magic || head[len(magic)] != version {
		return ErrDamaged
	}
	s.width = int(order.Uint16(head[len(magic)+1:]))
	docs, ok := sections[docsName]
	if !ok || docs.size%s.stride() != 0 {
		return ErrDamaged
	}
	s.docsAt, s.count = docs.from, docs.size/s.stride()
	delete(sections, docsName)
	s.dicts = map[string]Dict{}
	for name, at := range sections {
		d, err := newDict(s, at.from, at.size)
		if err != nil {
			return fmt.Errorf("%w: dictionary %q", err, name)
		}
		s.dicts[name] = d
	}
	return nil
}

// read gives the bytes from one place to another, within what the sums
// cover, once each chunk of them has matched its sum. It panics on one
// that does not, which Guard makes an error of.
func (s *Segment) read(from, to int) []byte {
	if from < 0 || to < from || to > s.covered {
		panic(ErrDamaged)
	}
	if s.file != nil {
		return s.streamed(from, to)
	}
	for c := from / chunkSize; c*chunkSize < to; c++ {
		if s.checked[c/64].Load()&(1<<(c%64)) == 0 {
			s.check(c)
		}
	}
	return s.data[from:to:to]
}

// check matches a mapped chunk against its sum, and notes that it did.
func (s *Segment) check(c int) {
	s.match(c, s.data[c*chunkSize:])
	s.checked[c/64].Or(1 << (c % 64))
}

// match matches a chunk, which b begins with, against its sum.
func (s *Segment) match(c int, b []byte) {
	size := min(chunkSize, s.covered-c*chunkSize)
	if crc32.Checksum(b[:size], castagnoli) != order.Uint32(s.sums[4*c:]) {
		panic(fmt.Errorf("%w: %s at %d", ErrDamaged, s.path,
			c*chunkSize))
	}
}

// Verify reads all of the file and checks every chunk, which is for after
// a fault has put it in doubt. It stops when ctx ends.
func (s *Segment) Verify(ctx context.Context) error {
	return Guard(func() error {
		for c := range chunks(s.covered) {
			if err := ctx.Err(); err != nil {
				return err
			}
			s.check(c)
		}
		return nil
	})
}

// stride is the size of one document.
func (s *Segment) stride() int { return idSize + lenSize + s.width }

// Path is the file's.
func (s *Segment) Path() string { return s.path }

// Size is the file's, in bytes.
func (s *Segment) Size() int { return s.size }

// Width is the size of a document's fields.
func (s *Segment) Width() int { return s.width }

// Len is how many documents it has.
func (s *Segment) Len() int { return s.count }

// Words is the sum of their lengths.
func (s *Segment) Words() uint64 { return s.words }

// Doc gives the n-th document. Its fields point into the map.
func (s *Segment) Doc(n int) (id int64, words uint32, fields []byte) {
	if n < 0 || n >= s.count {
		panic(ErrDamaged)
	}
	at := s.docsAt + n*s.stride()
	b := s.read(at, at+s.stride())
	return signed64(order.Uint64(b)), order.Uint32(b[idSize:]),
		b[idSize+lenSize:]
}

// Glance gives the n-th document's fields as they lie in a segment Open
// gave, not matched with the sums, for a look that can only refuse it. A
// chunk is matched only the first time, so matching it for such a look
// would hide damage done to it later, which Doc is then to find.
func (s *Segment) Glance(n int) []byte {
	if n < 0 || n >= s.count {
		panic(ErrDamaged)
	}
	end := s.docsAt + (n+1)*s.stride()
	return s.data[end-s.width : end : end]
}

// ID is the n-th document's id.
func (s *Segment) ID(n int) int64 {
	id, _, _ := s.Doc(n)
	return id
}

// Find gives the number of the document with an id.
func (s *Segment) Find(id int64) (int, bool) {
	low, high := 0, s.count
	for low < high {
		mid := int(uint(low+high) >> 1)
		if s.ID(mid) < id {
			low = mid + 1
		} else {
			high = mid
		}
	}
	return low, low < s.count && s.ID(low) == id
}

// Dict is the dictionary of a name, which is empty when there is none.
func (s *Segment) Dict(name string) Dict { return s.dicts[name] }

// Dicts names the dictionaries, in order.
func (s *Segment) Dicts() []string {
	var names []string
	for name := range s.dicts {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Acquire holds the segment until a Release. Only a holder may call it.
func (s *Segment) Acquire() { s.refs.Add(1) }

// Release lets go. The last to do so unmaps the file.
func (s *Segment) Release() {
	if s.refs.Add(-1) > 0 {
		return
	}
	// A map that cannot be let go costs only its addresses, and a file
	// that was only read, nothing.
	if s.file != nil {
		_ = s.file.Close()
	} else {
		_ = syscall.Munmap(s.data)
	}
	s.data, s.sums, s.dicts, s.held = nil, nil, nil, nil
	if last := s.last.Load(); last != nil {
		(*last)()
	}
}

// Last has f run once the segment is let go by all.
func (s *Segment) Last(f func()) { s.last.Store(&f) }

// Guard runs a reading of segments, and makes an error of a fault in a
// map, as when a file has been cut under it, and of what does not match
// its sum or cannot be read. Any other panic goes on.
func Guard(read func() error) (err error) {
	was := debug.SetPanicOnFault(true)
	defer func() {
		debug.SetPanicOnFault(was)
		p := recover()
		if p == nil {
			return
		}
		_, fault := p.(interface{ Addr() uintptr })
		if cause, ok := p.(error); fault ||
			ok && errors.Is(cause, ErrDamaged) {
			err = fmt.Errorf("%w: %v", ErrDamaged, p)
			return
		}
		panic(p)
	}()
	return read()
}
