package segment

import (
	"os"
	"syscall"
)

// uncached asks that what is read and written through f not be kept in the
// file cache, where it would push out others' pages. It is only asked: one
// refused costs no more than the cache.
func uncached(f *os.File) {
	_, _, _ = syscall.Syscall(syscall.SYS_FCNTL, f.Fd(),
		syscall.F_NOCACHE, 1)
}
