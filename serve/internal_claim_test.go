// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"
)

// TestAFolderThatCannotBeClaimed claims folders in which each step fails.
//
//	tests: claim, listen
//	behaviour: says why a folder cannot be taken, and takes nothing
//	ft:id=karl.serve.claim.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=temp-files;not-root
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAFolderThatCannotBeClaimed(t *testing.T) {
	t.Parallel()
	// The lock's name is taken by a directory, and the socket's by one
	// that is not empty, which cannot be cleared away.
	locked, socketed := t.TempDir(), t.TempDir()
	err := errors.Join(os.Mkdir(filepath.Join(locked, lockName), 0o700),
		os.MkdirAll(filepath.Join(socketed, socketName, "in"), 0o700))
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[string]string{"lock": locked, "socket": socketed}
	if os.Getuid() != 0 {
		// Another's folder, whose mode cannot be changed.
		dirs["another's"] = "/var/empty"
	}
	for what, dir := range dirs {
		listener, release, err := claim(dir)
		if err == nil || listener != nil || release != nil {
			t.Errorf("%s: claimed %s: %v", what, dir, err)
		}
	}
}

// TestALockThatCannotBeTaken locks a file already closed.
//
//	tests: listen
//	behaviour: gives a lock's failure as it is, not as karl running
//	ft:id=karl.serve.claim.lock_failure
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestALockThatCannotBeTaken(t *testing.T) {
	t.Parallel()
	lock, err := os.Create(filepath.Join(t.TempDir(), lockName))
	if err != nil || lock.Close() != nil {
		t.Fatal(err)
	}
	listener, err := listen(lock, filepath.Join(t.TempDir(), socketName))
	if listener != nil || !errors.Is(err, syscall.EBADF) {
		t.Errorf("got %v", err)
	}
}

// TestSleepWaits sleeps a while, and stops sleeping when told.
//
//	tests: sleep
//	behaviour: waits the time given, unless the context ends first
//	ft:id=karl.serve.claim.sleep
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=timing
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSleepWaits(t *testing.T) {
	t.Parallel()
	ended, end := context.WithCancel(t.Context())
	end()
	for name, c := range map[string]struct {
		ctx        context.Context
		wait, want time.Duration
	}{
		"to the end": {t.Context(), 5 * time.Millisecond,
			5 * time.Millisecond},
		"told to stop": {ended, time.Hour, 0},
	} {
		start := time.Now()
		sleep(c.ctx, c.wait)
		if took := time.Since(start); took < c.want || took > time.Minute {
			t.Errorf("%s: slept %v", name, took)
		}
	}
}

// TestFreeDiskOfNowhere asks the free disk where there is nothing, and
// where there is something.
//
//	tests: freeAt
//	behaviour: fails where the disk cannot be read, and reads it elsewhere
//	ft:id=karl.serve.claim.free_disk
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestFreeDiskOfNowhere(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for path, fails := range map[string]bool{
		dir: false, filepath.Join(dir, "none"): true,
	} {
		free, err := freeAt(path)()
		if (err != nil) != fails || (free == 0) != fails {
			t.Errorf("%s: %d, %v", path, free, err)
		}
	}
}

// TestRequestsNoClientSends reads requests Ask would not send: one too
// long, one that stops arriving, and one that is not JSON.
//
//	tests: read
//	behaviour: refuses a request that is too long or does not arrive whole
//	ft:id=karl.serve.claim.requests
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestRequestsNoClientSends(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		body io.Reader
		want int
	}{
		"whole": {strings.NewReader(`{}`), http.StatusOK},
		"too long": {strings.NewReader(strings.Repeat("a", MaxRequest+1)),
			http.StatusRequestEntityTooLarge},
		"cut short": {iotest.ErrReader(io.ErrUnexpectedEOF),
			http.StatusBadRequest},
		"not JSON": {strings.NewReader(`{`), http.StatusBadRequest},
	} {
		r := httptest.NewRequest(http.MethodPost, "/ask", c.body)
		got, status, err := read(httptest.NewRecorder(), r)
		if status != c.want || (err == nil) != (c.want == http.StatusOK) ||
			(got == nil) == (c.want == http.StatusOK) {
			t.Errorf("%s: %d %v", name, status, err)
		}
	}
}
