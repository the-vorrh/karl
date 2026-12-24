package segment

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The segments of an index are those its manifest names. A segment is
// written and synced before a manifest names it, and a manifest is written,
// synced and renamed into place, so that whenever the process stops, the
// manifest on disk names whole files. What it does not name is left over.

const (
	// manifestMagic begins a manifest, and its version follows.
	manifestMagic = "KMAN\x01"
	// ext ends the name of a segment.
	ext = ".kseg"
)

// Manifest says what an index is made of.
type Manifest struct {
	// Seq counts the manifests written.
	Seq uint64
	// Segments are the file names of the segments, in order.
	Segments []string
	// State is the caller's.
	State []byte
}

// Name is the file name of the n-th segment made.
func Name(n uint64) string { return fmt.Sprintf("%016x%s", n, ext) }

// Commit writes a manifest at path in place of any there.
func Commit(path string, m Manifest, sync Syncer) error {
	b := binary.AppendUvarint([]byte(manifestMagic), m.Seq)
	b = binary.AppendUvarint(b, uint64(len(m.Segments)))
	for _, name := range m.Segments {
		b = binary.AppendUvarint(b, uint64(len(name)))
		b = append(b, name...)
	}
	b = binary.AppendUvarint(b, uint64(len(m.State)))
	// The state is written where it lies, not copied, as it is large.
	sum := crc32.Update(crc32.Checksum(b, castagnoli), castagnoli, m.State)
	if err := onDisk(path+temporary, sync, b, m.State,
		order.AppendUint32(nil, sum)); err != nil {
		return errors.Join(err, drop(path+temporary))
	}
	return Rename(path+temporary, path, sync)
}

// onDisk puts runs of bytes in a file, one after another, and on the disk.
func onDisk(path string, sync Syncer, runs ...[]byte) (err error) {
	// #nosec G304 -- an index's own file, under the folder karl is given
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	for _, b := range runs {
		if _, err := f.Write(b); err != nil {
			return err
		}
	}
	return sync(f)
}

// Load reads the manifest at path. One that is not there is
// os.ErrNotExist, and one not whole or of another version is ErrDamaged.
func Load(path string) (Manifest, error) {
	// #nosec G304 -- an index's own file, under the folder karl is given
	b, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	end := len(b) - 4
	if end < len(manifestMagic) ||
		string(b[:len(manifestMagic)]) != manifestMagic ||
		crc32.Checksum(b[:end], castagnoli) != order.Uint32(b[end:]) {
		return Manifest{}, fmt.Errorf("%w: %s", ErrDamaged, path)
	}
	var m Manifest
	err = Guard(func() error {
		m = decodeManifest(b[len(manifestMagic):end])
		return nil
	})
	return m, err
}

// decodeManifest reads what follows the mark. One that cannot be read is
// damaged, which Guard makes an error of.
func decodeManifest(b []byte) Manifest {
	e := Entries{rest: b}
	m := Manifest{Seq: e.number()}
	for range e.number() {
		name := string(e.take(e.number()))
		if name != filepath.Base(name) ||
			!strings.HasSuffix(name, ext) {
			panic(ErrDamaged)
		}
		m.Segments = append(m.Segments, name)
	}
	m.State = e.take(e.number())
	return m
}

// Sweep removes from a directory the segments that none of the manifests
// name, and the files left half written.
func Sweep(dir string, keep ...Manifest) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	named := func(name string) bool {
		return slices.ContainsFunc(keep, func(m Manifest) bool {
			return slices.Contains(m.Segments, name)
		})
	}
	var errs []error
	for _, f := range files {
		name := f.Name()
		over := strings.HasSuffix(name, ext) && !named(name)
		if over || strings.HasSuffix(name, temporary) {
			errs = append(errs, drop(filepath.Join(dir, name)))
		}
	}
	return errors.Join(errs...)
}
