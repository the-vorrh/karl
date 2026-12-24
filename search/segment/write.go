package segment

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
)

// temporary ends the name of a file still being written.
const temporary = ".tmp"

// errOrder says a writer was given something out of its order.
var errOrder = errors.New("segment: written out of order")

// Writer writes a segment: its documents first, in order of id, and then
// each dictionary, its keys in order. The first failure is kept, and Finish
// gives it.
type Writer struct {
	path string
	file *os.File
	out  *bufio.Writer
	// sum is of the chunk being written, and sums of those before it.
	sum  uint32
	sums []byte
	// words counts those of the documents.
	words uint64
	// at is how much has been written.
	at       int
	width    int
	sections []section
	err      error
	// docs counts the documents, and lastID is the last one's.
	docs   int
	lastID int64
	// dict is the dictionary being written, if one is.
	dict struct {
		open   bool
		last   []byte
		count  int
		starts []int
	}
	// sync forces a file, or a directory, on to the disk.
	sync Syncer
	// entry is scratch for one entry or document.
	entry []byte
}

// Syncer forces what has been written to a file on to the disk.
type Syncer func(*os.File) error

// Sync is the Syncer that does so.
func Sync(f *os.File) error { return f.Sync() }

// Create begins a segment to be written at path, whose documents have
// fields of the width given. What it writes it puts on the disk with sync.
func Create(path string, width int, sync Syncer) (*Writer, error) {
	if width < 0 || width > math.MaxUint16 {
		return nil, fmt.Errorf("segment: fields of %d bytes", width)
	}
	// #nosec G304 -- an index's own file, under the folder karl is given
	f, err := os.OpenFile(path+temporary,
		os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	w := &Writer{path: path, file: f, width: width, sync: sync}
	w.out = bufio.NewWriterSize(f, 4*chunkSize)
	head := append([]byte(magic), version)
	w.put(order.AppendUint16(head, uint16(width)))
	w.sections = []section{{name: docsName, from: w.at}}
	return w, nil
}

// put writes bytes, and sums them chunk by chunk.
func (w *Writer) put(b []byte) {
	if w.err != nil {
		return
	}
	_, w.err = w.out.Write(b)
	for len(b) > 0 {
		n := min(len(b), chunkSize-w.at%chunkSize)
		w.sum = crc32.Update(w.sum, castagnoli, b[:n])
		w.at, b = w.at+n, b[n:]
		if w.at%chunkSize == 0 {
			w.summed()
		}
	}
}

// summed keeps the sum of a chunk that is done.
func (w *Writer) summed() {
	w.sums, w.sum = order.AppendUint32(w.sums, w.sum), 0
}

// Doc writes the next document, which must have a higher id than the last.
func (w *Writer) Doc(id int64, words uint32, fields []byte) {
	if len(w.sections) != 1 || len(fields) != w.width ||
		w.docs > 0 && id <= w.lastID {
		w.fail(errOrder)
		return
	}
	w.docs, w.lastID = w.docs+1, id
	w.words += uint64(words)
	b := order.AppendUint64(w.entry[:0], bits64(id))
	w.entry = append(order.AppendUint32(b, words), fields...)
	w.put(w.entry)
}

// fail keeps the first failure.
func (w *Writer) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

// Dict begins a dictionary, ending the section before it.
func (w *Writer) Dict(name string) {
	w.end()
	w.sections = append(w.sections, section{name: name, from: w.at})
	w.dict.open, w.dict.count = true, 0
	w.dict.last, w.dict.starts = w.dict.last[:0], w.dict.starts[:0]
}

// Add writes the next entry of the dictionary begun, whose key must come
// after the last.
func (w *Writer) Add(key, value []byte) {
	if !w.dict.open ||
		w.dict.count > 0 && bytes.Compare(key, w.dict.last) <= 0 {
		w.fail(errOrder)
		return
	}
	shared := 0
	if w.dict.count%blockKeys == 0 {
		from := w.sections[len(w.sections)-1].from
		w.dict.starts = append(w.dict.starts, w.at-from)
	} else {
		shared = common(w.dict.last, key)
	}
	w.dict.count++
	w.dict.last = append(w.dict.last[:0], key...)
	b := binary.AppendUvarint(w.entry[:0], uint64(shared))
	b = binary.AppendUvarint(b, uint64(len(key)-shared))
	b = append(b, key[shared:]...)
	b = binary.AppendUvarint(b, uint64(len(value)))
	w.entry = append(b, value...)
	w.put(w.entry)
}

// common is how much two keys share at the front.
func common(a, b []byte) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// end closes the section being written.
func (w *Writer) end() {
	if w.dict.open {
		var b []byte
		for _, at := range w.dict.starts {
			b = order.AppendUint64(b, Unsigned(at))
		}
		w.put(order.AppendUint32(b, Count32(len(w.dict.starts))))
		w.dict.open = false
	}
	s := &w.sections[len(w.sections)-1]
	if s.size == 0 {
		s.size = w.at - s.from
	}
}

// Finish writes what remains, puts the file on the disk under its name,
// and opens it.
func (w *Writer) Finish() (*Segment, error) {
	w.end()
	if w.err == nil {
		w.err = w.foot()
	}
	if w.err == nil {
		w.err = w.sync(w.file)
	}
	w.err = errors.Join(w.err, w.file.Close())
	if w.err == nil {
		w.err = Rename(w.path+temporary, w.path, w.sync)
	}
	if w.err != nil {
		return nil, errors.Join(w.err, drop(w.path+temporary))
	}
	return Open(context.Background(), w.path)
}

// foot writes the table, the sums of the chunks before it, and what says
// where they are, under a sum of their own.
func (w *Writer) foot() error {
	at := w.at
	if at%chunkSize != 0 {
		w.summed()
	}
	b := encodeTable(nil, w.sections)
	sums := at + len(b)
	b = append(b, w.sums...)
	b = order.AppendUint64(b, Unsigned(at))
	b = order.AppendUint64(b, Unsigned(sums))
	b = order.AppendUint64(b, w.words)
	b = order.AppendUint32(b, crc32.Checksum(b, castagnoli))
	if _, err := w.out.Write(append(b, tail...)); err != nil {
		return err
	}
	return w.out.Flush()
}

// Abort gives up the file.
func (w *Writer) Abort() error {
	return errors.Join(w.file.Close(), drop(w.path+temporary))
}

// drop removes a file that may not be there.
func drop(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Rename renames a file and puts the change of its directory on the disk,
// so that it stays when the machine stops.
func Rename(from, to string, sync Syncer) (err error) {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	return sync(dir)
}
