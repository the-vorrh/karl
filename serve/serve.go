package serve

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/sentinel"
	"github.com/the-vorrh/karl/stream"
)

// Listed is a source and when what it reads was last written.
type Listed struct {
	Source   stream.Source
	Modified time.Time
}

// Listing is what a lister found.
type Listing struct {
	Sources  []Listed
	Failures []Failure
	// Same says nothing has changed since the last listing, which holds.
	Same bool
}

// Lister finds the sources of one harness or of the archive. With again
// set it must give a listing, though nothing changed.
type Lister interface {
	List(ctx context.Context, again bool) Listing
}

// Follower brings the index up to date.
type Follower interface {
	Follow(ctx context.Context) error
}

// Collect puts sources into the store, as collect.Run does.
type Collect func(
	context.Context, iter.Seq2[stream.Source, error],
) (collect.Report, error)

// Parts are what a server works with, made once it has its folder.
type Parts struct {
	Listers  []Lister
	Collect  Collect
	Follower Follower
	Karl     Karl
	// Ping says whether the database answers.
	Ping func(context.Context) error
	// Free is the free disk, in bytes, where karl's folder is.
	Free func() (uint64, error)
	// Sizes says how much the store holds, by name.
	Sizes func(context.Context) (map[string]int64, error)
	// IndexBytes and Segments are the size of the search index and how
	// many segments it is in. Each may be nil, costs nothing, and may be
	// asked at any time.
	IndexBytes, Segments func() int64
	// Rereading says part of the search index is being read again from
	// the store. It may be nil, and may be asked at any time.
	Rereading func() bool
	// Sentinel keeps what is watched of the sources. It may be nil.
	Sentinel sentinel.Marks
	// Lapse drops what was kept to read on in files last written before
	// a time. It may be nil.
	Lapse func(context.Context, time.Time) error
	// Release lets go of what a load left held, and may be nil.
	Release func()
	// Close lets go of what the parts hold, and may be nil.
	Close func()
}

// Server is one karl.
type Server struct {
	config Config
	timing Timing
	log    *slog.Logger
	// build makes the parts, which may take as long as loading an index.
	build func(context.Context) (Parts, error)
	// now, sleep and after are the clock, which tests replace.
	now   func() time.Time
	sleep func(context.Context, time.Duration)
	after func(time.Duration) <-chan time.Time

	// cancel ends the work. done is closed once it has ended, and served
	// once the socket is closed.
	cancel context.CancelFunc
	done   chan struct{}
	served chan struct{}
	http   *http.Server
	// release gives up the folder.
	release func()
	// looks holds a request to look now.
	looks chan struct{}

	// mu guards what follows, which questions read.
	mu    sync.Mutex
	state state
}

// New makes a server of the real parts. It reads and opens nothing.
func New(config Config) (*Server, error) {
	if err := config.check(); err != nil {
		return nil, err
	}
	return newServer(config, real(config)), nil
}

// newServer makes a server with its parts still to be made.
func newServer(
	config Config, build func(context.Context) (Parts, error),
) *Server {
	s := &Server{
		config: config, timing: config.Timing.filled(), build: build,
		log: config.Logger, looks: make(chan struct{}, 1),
		state: state{trouble: map[string]error{},
			passes: passes{over: make(chan struct{})}},
		now: time.Now, sleep: sleep, after: time.After,
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	return s
}

// sleep waits, unless the context ends first.
func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// Start takes karl's folder, begins answering and begins to keep current,
// and returns. It fails if another karl has the folder. The work does not
// end with ctx: Stop ends it.
func (s *Server) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	listener, release, err := claim(s.config.Dir)
	if err != nil {
		return err
	}
	s.limit()
	work, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.cancel, s.release, s.done = cancel, release, make(chan struct{})
	s.http = &http.Server{Handler: s.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return work
		},
	}

	served := make(chan struct{})
	s.served = served
	go func() {
		defer close(served)
		_ = s.http.Serve(listener)
	}()
	go s.run(work)
	s.log.Info("karl is serving", "socket", listener.Addr().String())
	return nil
}

// Stop ends the work and the answering, within the deadline of ctx. Work
// that has not ended by then is left, and the folder stays taken until the
// process goes.
func (s *Server) Stop(ctx context.Context) error {
	if s.cancel == nil {
		return nil
	}
	s.cancel()
	err := s.http.Shutdown(ctx)
	// Serving closes the socket as it returns, which may be after.
	<-s.served
	select {

	case <-s.done:
	case <-ctx.Done():
		return errors.Join(err, fmt.Errorf("serve: still working: %w",
			ctx.Err()))
	}
	s.release()
	s.cancel = nil
	return err
}

// claim takes karl's folder for this process: its lock, and a socket in it.
// A socket left by a process that has died is replaced.
func claim(dir string) (net.Listener, func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("serve: %w", err)
	}
	// #nosec G302 -- a folder needs the search bit; only its owner has it
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("serve: %w", err)
	}
	// #nosec G304 -- karl's own lock, in the folder the config names
	lock, err := os.OpenFile(filepath.Join(dir, lockName),
		os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("serve: %w", err)
	}
	listener, err := listen(lock, filepath.Join(dir, socketName))
	if err != nil {
		_ = lock.Close()
		return nil, nil, fmt.Errorf("serve: %w", err)
	}
	return listener, func() { letGo(lock) }, nil
}

// letGo gives the folder up. Closing the file alone gives it up only once
// nothing else has the file open, as a process being started may for a
// moment, and then the next to claim the folder is refused.
func letGo(lock *os.File) {
	// #nosec G115 -- a descriptor is a small number
	_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	_ = lock.Close()
}

// errRunning says another process has the folder.
var errRunning = errors.New("karl is already running")

// listen takes the lock, which the system lets go of when a process dies,
// and only then clears away a socket nothing answers.
func listen(lock *os.File, path string) (net.Listener, error) {
	err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, errRunning
	}
	if err != nil {
		return nil, err
	}
	if conn, err := net.Dial("unix", path); err == nil {
		return nil, errors.Join(errRunning, conn.Close())
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return net.Listen("unix", path)
}

// limited is how far the heap may grow past what is live, in percent, when
// karl keeps within a limit: half what a program has by default.
const limited = 50

// limit has the process keep within the memory it is told to. It is the
// process that is limited, and so there is no undoing it on Stop.
func (s *Server) limit() {
	if s.config.MemoryLimit == 0 {
		return
	}
	debug.SetMemoryLimit(int64(min(s.config.MemoryLimit, math.MaxInt64)))
	debug.SetGCPercent(limited)
}
