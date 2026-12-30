// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

//go:generate go tool mockgen -package servemock -destination servemock/serve.go . Lister,Follower,Answerer,Karl,Book

import (
	"context"
	"errors"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/collect/collectmock"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/serve/servemock"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

// errMade is a made up failure.
var errMade = errors.New("made up failure")

// limit is the least free disk of the tests' servers.
const limit = 1000

// rig is a server of parts a test controls. It stops at each sleep until
// the test lets it go, so that a test sees each pass end and nothing moves
// while it looks. A field is changed only then.
type rig struct {
	*serve.Server
	t      *testing.T
	dir    string
	client *serve.Client

	slept chan time.Duration
	wake  chan struct{}

	listing serve.Listing
	marks   map[string]string
	read    []string
	follows int
	// rereading says the index is reading part of itself again.
	rereading atomic.Bool
	down      error
	refused   error
	free      uint64
	ticks     chan time.Time
	followed  chan struct{}
	now       time.Time
	answerer  *servemock.MockAnswerer
	karl      *servemock.MockKarl
	// lapsed are the times before which state was asked to be dropped,
	// and lapsing is what that says.
	lapsed  []time.Time
	lapsing error
}

// folder is a new one with a path short enough for a socket.
func folder(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ks")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// configured is a config for a folder, answered by a mock.
func configured(t *testing.T, dir string) (
	serve.Config, *servemock.MockAnswerer,
) {
	answerer := servemock.NewMockAnswerer(gomock.NewController(t))
	return serve.Config{Dir: dir, Database: "postgres:///made-up",
		MinFree: limit, Answerer: answerer,
		Timing: serve.Timing{Rest: -1}}, answerer
}

// newRig makes a server that has not been started, its config changed by
// each of with.
func newRig(t *testing.T, with ...func(*serve.Config)) *rig {
	t.Helper()
	dir := folder(t)
	config, answerer := configured(t, dir)
	for _, change := range with {
		change(&config)
	}
	r := &rig{t: t, dir: dir, answerer: answerer,
		karl:   servemock.NewMockKarl(gomock.NewController(t)),
		client: serve.NewClient(dir), marks: map[string]string{},
		slept: make(chan time.Duration), wake: make(chan struct{}),
		free: limit, now: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
		ticks: make(chan time.Time), followed: make(chan struct{}, 8)}
	r.Server = serve.NewForTest(config,
		func(context.Context) (serve.Parts, error) { return r.parts(), nil })
	serve.SetClock(r.Server, func() time.Time { return r.now }, r.sleep,
		func(time.Duration) <-chan time.Time { return r.ticks })
	return r

}

// parts are mocks that answer from the rig's fields.
func (r *rig) parts() serve.Parts {
	ctl := gomock.NewController(r.t)
	lister := servemock.NewMockLister(ctl)
	lister.EXPECT().List(gomock.Any(), gomock.Any()).AnyTimes().DoAndReturn(
		func(context.Context, bool) serve.Listing { return r.listing })
	follower := servemock.NewMockFollower(ctl)
	follower.EXPECT().Follow(gomock.Any()).AnyTimes().DoAndReturn(
		func(context.Context) error {
			r.follows++
			select {
			case r.followed <- struct{}{}:
			default:
			}
			return nil
		})
	store := r.store(ctl)
	return serve.Parts{
		Listers: []serve.Lister{lister}, Follower: follower,
		Karl: r.karl,
		Collect: func(ctx context.Context,
			s iter.Seq2[stream.Source, error]) (collect.Report, error) {
			return collect.Run(ctx, store, s)
		},
		Ping:       func(context.Context) error { return r.down },
		Free:       func() (uint64, error) { return r.free, nil },
		IndexBytes: func() int64 { return 5 },
		Segments:   func() int64 { return 2 },
		Rereading:  r.rereading.Load,
		Lapse: func(_ context.Context, before time.Time) error {
			r.lapsed = append(r.lapsed, before)
			return r.lapsing
		},
		Sizes: func(context.Context) (map[string]int64, error) {
			return map[string]int64{"events": 3}, r.down
		},
	}
}

// store is a mock store that keeps the marks.
func (r *rig) store(ctl *gomock.Controller) *collectmock.MockStore {
	any := gomock.Any()
	m := collectmock.NewMockStore(ctl)
	m.EXPECT().Mark(any, any).AnyTimes().DoAndReturn(
		func(_ context.Context, name string) (string, error) {
			return r.marks[name], nil
		})
	m.EXPECT().SetMark(any, any, any).AnyTimes().DoAndReturn(
		func(_ context.Context, name, mark string) error {
			if r.refused != nil {
				return r.refused
			}
			r.marks[name] = mark
			return nil
		})
	m.EXPECT().Put(any, any, any).AnyTimes()
	return m
}

// sleep tells the test and waits to be let go.
func (r *rig) sleep(ctx context.Context, d time.Duration) {
	select {
	case r.slept <- d:
	case <-ctx.Done():
		return
	}
	select {
	case <-r.wake:
	case <-ctx.Done():
	}
}

// start starts the server until the test ends.
func (r *rig) start() {
	r.t.Helper()
	if err := r.Start(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { r.stop() })
}

// stop stops it, which must work.
func (r *rig) stop() {
	r.t.Helper()
	if err := r.Stop(context.Background()); err != nil {
		r.t.Error(err)
	}
}

// rest waits for the server to sleep and says for how long.
func (r *rig) rest() time.Duration { return <-r.slept }

// pass lets a sleeping server go and waits for it to sleep again, and says
// what was read meanwhile.
func (r *rig) pass() []string {
	r.read = nil
	r.wake <- struct{}{}
	r.rest()
	return r.read
}

// source is a made up session written at a minute. It notes being read,
// and with a stamp of "!" cannot be.
func (r *rig) source(origin, stamp string, minute int) serve.Listed {
	items := func(yield func(stream.Item, error) bool) {
		r.read = append(r.read, origin)
		if strings.HasPrefix(stamp, "!") {
			yield(stream.Item{}, errMade)
			return
		}
		yield(stream.Item{Key: origin}, nil)
	}
	source := stream.Source{Origin: origin, Stamp: stamp, Items: items,
		Session: stream.Session{Key: "key " + origin}}
	at := time.Date(2001, 1, 1, 0, minute, 0, 0, time.UTC)
	return serve.Listed{Source: source, Modified: at}
}

// lists sets what the lister finds.
func (r *rig) lists(sources ...serve.Listed) {
	r.listing = serve.Listing{Sources: sources}
}

// status asks over the socket.
func (r *rig) status() serve.Status {
	r.t.Helper()
	status, err := r.client.Status(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	return status
}

// ask asks over the socket.
func (r *rig) ask(request string) serve.Reply {
	r.t.Helper()
	reply, err := r.client.Ask(r.t.Context(), []byte(request))
	if err != nil {
		r.t.Fatal(err)
	}
	return reply
}

// says makes the answerer give an answer to any question.
func (r *rig) says(answer string) {
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).AnyTimes().Return(text(answer), nil)
}

// text is an answer with no receipt.
func text(answer string) serve.Given { return serve.Given{Text: answer} }

// within is the path of a file in the rig's folder.
func (r *rig) within(name string) string { return filepath.Join(r.dir, name) }
