// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/the-vorrh/karl/lines"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

// TestAsk passes a request through as it came and gives back the answer,
// with how current it is.
//
//	tests: Server, Client.Ask
//	behaviour: passes a request through and gives the answer back
//	anti-test of: TestAnswerDuringALoad
//	ft:id=karl.serve.answer.ask
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAsk(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	const request = `{"find":  "a made up thing"}`
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Not(gomock.Nil()),
		[]byte(request), gomock.Any()).Return(text("here"), nil)
	r.start()
	r.rest()
	if got := r.ask(request); got.Answer != "here" || got.Reason != "" ||
		got.As.Behind {
		t.Fatalf("got %+v", got)
	}
}

// TestAnswerDuringALoad asks while a source is part way through being
// collected.
//
//	tests: Server
//	behaviour: answers during a long collection, saying it is behind
//	ft:id=karl.serve.answer.answer_during_a_load
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAnswerDuringALoad(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.says("so far")
	reading, release := make(chan struct{}), make(chan struct{})
	slow := r.source("slow", "1", 1)
	slow.Source.Items = func(func(stream.Item, error) bool) {
		close(reading)
		<-release
	}
	r.lists(slow)
	r.start()
	<-reading
	got, s := r.ask(`{}`), r.status()
	if got.Answer != "so far" || !got.As.Behind || got.As.Waiting != 1 ||
		s.Doing != "collecting" {
		t.Fatalf("got %+v, %+v", got, s)
	}
	close(release)
	r.rest()
}

// TestStillLoading answers that the index is not there yet.
//
//	tests: Server
//	behaviour: says so when the index is still loading
//	anti-test of: TestAsk
//	ft:id=karl.serve.answer.still_loading
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestStillLoading(t *testing.T) {
	t.Parallel()
	dir := folder(t)
	config, _ := configured(t, dir)
	making := make(chan struct{})
	s := serve.NewForTest(config, func(ctx context.Context) (
		serve.Parts, error) {
		close(making)
		<-ctx.Done()
		return serve.Parts{}, ctx.Err()
	})
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Until then it is only starting.
	<-making
	client := serve.NewClient(dir)
	got, err := client.Ask(t.Context(), []byte(`{}`))
	status, other := client.Status(t.Context())
	if err != nil || other != nil || !strings.Contains(got.Reason, "loading") ||
		status.Doing != "checking its index" || !status.Behind {
		t.Fatalf("got %+v %+v %v %v", got, status, err, other)
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// TestAskWithNoDatabase gives the reason in place of an answer, and answers
// again once the database is back.
//
//	tests: Server
//	behaviour: answers with why while the database is away
//	ft:id=karl.serve.answer.ask_with_no_database
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestAsk
//	added: 2026-12-22
func TestAskWithNoDatabase(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.says("back")
	r.start()
	r.rest()
	// It goes away between passes, so only the question finds out.
	r.down = errMade
	if got := r.ask(`{}`); got.Answer != "" ||
		!strings.Contains(got.Reason, "start Postgres") {
		t.Fatalf("got %+v", got)
	}
	if s := r.status(); !s.Behind || len(s.Trouble) != 1 {
		t.Fatalf("got %+v", s)
	}
	r.down = nil
	if got := r.ask(`{}`); got.Answer != "back" || got.As.Behind {
		t.Fatalf("got %+v", got)
	}
}

// TestRefused checks each thing that is not answered, and why.
//
//	tests: Server
//	behaviour: refuses what is too large or not JSON, and says why
//	ft:id=karl.serve.answer.refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), []byte(`"big"`),
		gomock.Any()).Return(
		text(strings.Repeat("a", serve.MaxAnswer+1)), nil)
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), []byte(`"bad"`),
		gomock.Any()).Return(text(""), errors.New("made up complaint"))
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), []byte(`"max"`),
		gomock.Any()).Return(
		text(strings.Repeat("<", serve.MaxAnswer)), nil)
	r.start()
	r.rest()
	long := `"` + strings.Repeat("a", serve.MaxRequest) + `"`
	for request, reason := range map[string]string{
		long: "65536", `{`: "not JSON", `"big"`: "megabyte",
		`"bad"`: "made up complaint",
	} {
		got := r.ask(request)
		if got.Answer != "" || !strings.Contains(got.Reason, reason) {
			t.Errorf("want %q, got %.80q", reason, got.Reason)
		}
	}
	if got := r.ask(`"max"`); len(got.Answer) != serve.MaxAnswer {
		t.Errorf("an answer at the limit came as %d", len(got.Answer))
	}
}

// TestClientGoesAway cancels a question part way and wants its work ended.
//
//	tests: Server, Client.Ask
//	behaviour: cancels the work of a client that goes away
//	ft:id=karl.serve.answer.client_goes_away
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestClientGoesAway(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	asked, ended := make(chan struct{}), make(chan struct{})
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).DoAndReturn(func(ctx context.Context,
		_ serve.Karl, _ []byte, _ serve.Currency) (serve.Given, error) {
		close(asked)
		<-ctx.Done()
		close(ended)
		return text(""), ctx.Err()
	})
	r.start()
	r.rest()
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-asked; cancel() }()
	_, err := r.client.Ask(ctx, []byte(`{}`))
	<-ended
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// TestManyAtOnce holds each question until all of them are being worked.
//
//	tests: Server
//	behaviour: works on several questions at once
//	ft:id=karl.serve.answer.many_at_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestManyAtOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	var all, asked sync.WaitGroup
	all.Add(3)
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).Times(3).DoAndReturn(func(context.Context,
		serve.Karl, []byte, serve.Currency) (serve.Given, error) {
		all.Done()
		all.Wait()
		return text("together"), nil
	})
	r.start()
	r.rest()
	for range 3 {
		asked.Go(func() {
			if got := r.ask(`{}`); got.Answer != "together" {
				t.Errorf("got %+v", got)
			}
		})
	}
	asked.Wait()
}

// TestNotRunning says plainly that nothing is serving, with no folder, and
// with a socket left behind.
//
//	tests: Client
//	behaviour: says that karl is not running
//	ft:id=karl.serve.answer.not_running
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestNotRunning(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	for i := range 2 {
		client := serve.NewClient(r.dir)
		_, err := client.Ask(t.Context(), []byte(`{}`))
		_, other := client.Status(t.Context())
		if !errors.Is(err, serve.ErrNotRunning) ||
			!errors.Is(other, serve.ErrNotRunning) {
			t.Fatal(err, other)
		}
		if i == 0 {
			leave(t, r.within("karl.sock"))
		}
	}
}

// leave makes a socket that nothing listens on, as a killed process does.
func leave(t *testing.T, path string) {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestStaleSocket starts over a socket left by a process that died.
//
//	tests: Server.Start
//	behaviour: replaces a socket that nothing answers
//	ft:id=karl.serve.answer.stale_socket
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestStaleSocket(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	leave(t, r.within("karl.sock"))
	r.start()
	r.rest()
	r.status()
}

// TestSocketInUse leaves alone what another process holds, whether that is
// a karl or something else listening.
//
//	tests: Server.Start
//	behaviour: does not take a socket a live process holds
//	anti-test of: TestStaleSocket
//	ft:id=karl.serve.answer.socket_in_use
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestSocketInUse(t *testing.T) {
	t.Parallel()
	first, second := newRig(t), newRig(t)
	first.start()
	first.rest()
	config, _ := configured(t, first.dir)
	again := serve.NewForTest(config, nil)
	if err := again.Start(t.Context()); err == nil {
		t.Fatal("a second karl took the folder")
	}
	first.status()
	listener, err := net.Listen("unix", second.within("karl.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	if err := second.Start(t.Context()); err == nil {
		t.Fatal("a listening socket was taken")
	}
}

// TestStopAndStartAgain gives up the folder for the next.
//
//	tests: Server.Stop
//	behaviour: gives up the folder so the next can take it
//	ft:id=karl.serve.answer.stop_and_start_again
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestStopAndStartAgain(t *testing.T) {
	t.Parallel()
	first := newRig(t)
	if err := first.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	first.rest()
	first.stop()
	_, err := first.client.Status(t.Context())
	config, _ := configured(t, first.dir)
	second := serve.NewForTest(config, func(context.Context) (
		serve.Parts, error) {
		return first.parts(), nil
	})
	if !errors.Is(err, serve.ErrNotRunning) {
		t.Fatal(err)
	}
	if err := second.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := second.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// TestStopWithinItsDeadline gives up waiting for work that will not end,
// and keeps the folder, since the work still holds it.
//
//	tests: Server.Stop
//	behaviour: returns by its deadline and keeps the folder
//	anti-test of: TestStopAndStartAgain
//	ft:id=karl.serve.answer.stop_within_its_deadline
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestStopWithinItsDeadline(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	reading, release := make(chan struct{}), make(chan struct{})
	stuck := r.source("stuck", "1", 1)
	stuck.Source.Items = func(func(stream.Item, error) bool) {
		close(reading)
		<-release
	}
	r.lists(stuck)
	if err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-reading
	over, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Stop(over); err == nil {
		t.Fatal("stopped with work still going")
	}
	config, _ := configured(t, r.dir)
	if err := serve.NewForTest(config, nil).Start(t.Context()); err == nil {
		t.Fatal("the folder was given up")
	}
	close(release)
	r.stop()
}

// TestConfig checks that nothing is left to a default place.
//
//	tests: New
//	behaviour: refuses a config that leaves anything unsaid
//	ft:id=karl.serve.answer.config
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestConfig(t *testing.T) {
	t.Parallel()
	good, _ := configured(t, "/made/up")
	if _, err := serve.New(good); err != nil {
		t.Fatal(err)
	}
	for what, bad := range map[string]func(*serve.Config){
		"database": func(c *serve.Config) { c.Database = "" },
		"answerer": func(c *serve.Config) { c.Answerer = nil },
		"disk":     func(c *serve.Config) { c.MinFree = 0 },
		"folder":   func(c *serve.Config) { c.Dir = "karl" },
		"long": func(c *serve.Config) {
			c.Dir = "/" + strings.Repeat("a", 100)
		},
		"home": func(c *serve.Config) {
			c.Homes = []serve.Home{{Harness: "claude"}}
		},
		"harness": func(c *serve.Config) {
			c.Homes = []serve.Home{{Harness: "vim", Path: "/made/up"}}
		},
		"events": func(c *serve.Config) {
			c.Events = []lines.Dir{{Platform: "chatgpt", Path: "made"}}
		},
	} {
		c := good
		bad(&c)
		if _, err := serve.New(c); err == nil {
			t.Errorf("accepted with no good %s", what)
		}
	}
}
