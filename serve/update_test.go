// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/stream"
)

// updated asks for a look in the background.
func updated(r *rig, ctx context.Context) chan error {
	got := make(chan error, 1)
	go func() {
		_, err := r.client.Update(ctx)
		got <- err
	}()
	return got
}

// TestUpdateLooksAtOnce asks karl for a look while it waits between passes.
//
//	tests: Server.Update, Client.Update
//	behaviour: looks at once and says what it stored and what is failing
//	ft:id=karl.serve.update.looks
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestUpdateLooksAtOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.lists(r.source("old", "1", 1))
	r.start()
	r.rest()
	r.lists(r.source("old", "1", 1), r.source("new", "1", 2),
		r.source("bad", "!", 3))
	came, err := r.client.Update(t.Context())
	r.rest()
	if err != nil || came.Sessions != 1 || len(came.Failed) != 1 ||
		came.Failed[0].Origin != "bad" || len(came.Trouble) != 0 {
		t.Fatalf("got %+v, %v", came, err)
	}
	wants(t, r.read, "old", "bad", "new")
}

// TestUpdateWithNothingNew asks when nothing has changed.
//
//	tests: Server.Update
//	behaviour: says nothing came when nothing changed
//	anti-test of: TestUpdateLooksAtOnce
//	ft:id=karl.serve.update.nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestUpdateWithNothingNew(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.lists(r.source("old", "1", 1))
	r.start()
	r.rest()
	came, err := r.client.Update(t.Context())
	r.rest()
	if err != nil || came.Sessions != 0 || came.Events != 0 ||
		len(r.read) != 1 {
		t.Errorf("got %+v, %v, read %q", came, err, r.read)
	}
}

// TestUpdateWaitsOutThePassUnderWay asks while a pass is collecting, with
// something appearing meanwhile.
//
//	tests: Server.Update
//	behaviour: waits for a pass begun after it asked
//	ft:id=karl.serve.update.under_way
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=timing
//	ft:objective=none
//	ft:no-antitest=covered-by=TestUpdateLooksAtOnce
//	added: 2026-12-23
func TestUpdateWaitsOutThePassUnderWay(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	reading, release := make(chan struct{}), make(chan struct{})
	slow := r.source("slow", "1", 1)
	slow.Source.Items = func(func(stream.Item, error) bool) {
		close(reading)
		<-release
	}
	r.lists(slow)
	r.start()
	<-reading
	r.lists(slow, r.source("late", "1", 2))
	got := updated(r, t.Context())
	// The asking has to arrive before the pass is let finish.
	time.Sleep(20 * time.Millisecond)
	close(release)
	err := <-got
	r.rest()
	if err != nil || !strings.Contains(strings.Join(r.read, " "), "late") {
		t.Errorf("%v, read %q", err, r.read)
	}
}

// TestUpdateSaysWhyKarlCannotLook asks with the database away.
//
//	tests: Server.Update
//	behaviour: ends with what is wrong when a look cannot go on
//	ft:id=karl.serve.update.trouble
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestUpdateSaysWhyKarlCannotLook(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start()
	r.rest()
	r.down = errMade
	came, err := r.client.Update(t.Context())
	r.rest()
	if err != nil || len(came.Trouble) != 1 ||
		!strings.Contains(came.Trouble[0], "Postgres") {
		t.Errorf("got %+v, %v", came, err)
	}
}

// TestUpdateEndsWhenGivenUpOrStopped asks a karl whose pass never ends, and
// gives up, and then has karl stop.
//
//	tests: Server.Update, Client.Update
//	behaviour: ends when the asker gives up or karl stops
//	ft:id=karl.serve.update.given_up
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=timing
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestUpdateEndsWhenGivenUpOrStopped(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	reading, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	slow := r.source("slow", "1", 1)
	slow.Source.Items = func(func(stream.Item, error) bool) {
		close(reading)
		<-release
	}
	r.lists(slow)
	if err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-reading
	ctx, cancel := context.WithCancel(t.Context())
	got := updated(r, ctx)
	cancel()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Error("given up:", err)
	}
	asked := make(chan error, 1)
	go func() {
		_, err := r.Server.Update(context.Background())
		asked <- err
	}()
	stop, end := context.WithTimeout(context.Background(), time.Millisecond)
	defer end()
	_ = r.Stop(stop)
	release <- struct{}{}
	if err := <-asked; err == nil ||
		!strings.Contains(err.Error(), "stopping") {
		t.Error("stopped:", err)
	}
}

// TestAClientIsToldWhyNot asks over the socket with a karl that stops
// while it is asked.
//
//	tests: Server.update
//	behaviour: gives the reason over the socket when it cannot say what came
//	ft:id=karl.serve.update.reason
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAClientIsToldWhyNot(t *testing.T) {
	t.Parallel()
	dir := folder(t)
	config, _ := configured(t, dir)
	s := serve.NewForTest(config, func(ctx context.Context) (
		serve.Parts, error) {
		<-ctx.Done()
		return serve.Parts{}, ctx.Err()
	})
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() {
		_, err := serve.NewClient(dir).Update(context.Background())
		got <- err
	}()
	time.Sleep(20 * time.Millisecond)
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-got; err == nil ||
		!strings.Contains(err.Error(), "stopping") {
		t.Errorf("got %v", err)
	}
}
