// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/meter"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/puzzlemouth/daemon"
)

// TestMain runs the tests beside a Postgres of their own, which starts
// while the tests that need none are running.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.cmd.service.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestMain(m *testing.M) {
	var stop func()
	go func() {
		stop = pgtest.Start()
		close(serving)
	}()
	code := m.Run()
	<-serving
	stop()
	os.Exit(code)
}

// clock is the meters' clock.
var clock = time.Now

// serving is closed once Postgres has started.
var serving = make(chan struct{})

// folder is a new one with a path short enough for a socket.
func folder(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "kc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// ready is a service over a new database and a folder of its own.
func ready(t *testing.T) *service {
	t.Helper()
	<-serving
	set := settings{Dir: folder(t), Database: pgtest.Database(t),
		Port: defaultPort, MinFree: 1,
		Archives: []archived{{"made-up", folder(t)}}}
	return &service{set: set, meter: meter.New(set.Database, clock)}
}

// TestTheServiceStartsAndStops runs the hooks as the daemon does.
//
//	tests: service.start, service.stop
//	behaviour: serves karl's folder from start until stop
//	ft:id=karl.cmd.service.start_stop
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestTheServiceStartsAndStops(t *testing.T) {
	t.Parallel()
	s := ready(t)
	ctx := context.Background()
	if err := s.start(ctx, daemon.Runtime{}); err != nil {
		t.Fatal(err)
	}
	karl := serve.NewClient(s.set.Dir)
	if _, err := karl.Status(ctx); err != nil {
		t.Error(err)
	}
	second := &service{set: s.set, meter: meter.New(s.set.Database, clock)}
	if err := second.start(ctx, daemon.Runtime{}); err == nil {
		t.Error("two services took one folder")
	}
	if err := s.stop(ctx, daemon.Runtime{}); err != nil {
		t.Error(err)
	}
	if _, err := karl.Status(ctx); err == nil {
		t.Error("it answered once stopped")
	}
	if err := s.meter.Close(ctx); err != nil {
		t.Error(err)
	}
}

// TestMemory is measured with the sizes.
//
//	tests: memory
//	behaviour: says how much memory is in use
//	ft:id=karl.cmd.service.memory
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-23
func TestMemory(t *testing.T) {
	t.Parallel()
	got, err := memory(t.Context())
	if err != nil || got["memory.heap"] <= 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

// TestAServiceThatCannotStart lacks settings, or has ones that will not do.
//
//	tests: service.start
//	behaviour: refuses to start on settings it cannot run on
//	anti-test of: TestTheServiceStartsAndStops
//	ft:id=karl.cmd.service.cannot_start
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAServiceThatCannotStart(t *testing.T) {
	t.Parallel()
	whole := settings{Dir: "/k", Database: "postgres://[", MinFree: 1,
		Port: defaultPort, Archives: []archived{{"a", "/a"}}}
	relative, url := whole, whole
	relative.Dir = "k"
	url.Dir = folder(t)
	// One with a database to ask for, a folder that depends on where karl
	// starts, and one with nothing to read.
	relative.Database = "postgres://made@127.0.0.1:1/none"
	nothing := relative
	nothing.Dir, nothing.Archives = folder(t), nil
	for _, c := range []struct {
		set  settings
		want string
	}{
		{settings{}, "not set in"}, {nothing, "not set in"},
		{relative, ""}, {url, ""},
	} {
		s := &service{set: c.set,
			meter: meter.New(c.set.Database, clock)}
		err := s.start(t.Context(), daemon.Runtime{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.set, err)
		}
	}
}
