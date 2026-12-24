// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve

import (
	"context"
	"time"
)

// NewForTest makes a server of parts that a test chooses.
func NewForTest(
	config Config, build func(context.Context) (Parts, error),
) *Server {
	return newServer(config, build)
}

// Wrap changes the parts of a real server as they are made.
func Wrap(s *Server, wrap func(Parts) Parts) {
	build := s.build
	s.build = func(ctx context.Context) (Parts, error) {
		parts, err := build(ctx)
		return wrap(parts), err
	}
}

// SetClock gives a server a test's time, before it is started.
func SetClock(
	s *Server, now func() time.Time,
	sleep func(context.Context, time.Duration),
	after func(time.Duration) <-chan time.Time,
) {
	s.now, s.sleep, s.after = now, sleep, after
}

// NewHomeLister and NewArchiveLister are the real listers.
var (
	NewHomeLister    = newHomeLister
	NewArchiveLister = newArchiveLister
	NewEventsLister  = newEventsLister
)

// Opening is the store opened when first wanted.
type Opening = database

// NewOpening is one of a url.
func NewOpening(url string) *Opening { return &database{url: url} }

// Sizes is how much a database's store holds.
func Sizes(ctx context.Context, d *Opening) (map[string]int64, error) {
	return d.sizes(ctx)
}

// Shut lets a database go.
func Shut(d *Opening) { d.close() }

// Busiest is how many questions are worked on at once.
const Busiest = busiest
