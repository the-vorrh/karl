// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/serve/servemock"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"github.com/the-vorrh/vulture/cite"
	"go.uber.org/mock/gomock"
)

// calls are every way the database is asked.
func calls(ctx context.Context, d *serve.Opening) map[string]func() error {
	span, at := stream.Span{}, base
	s := stream.Session{Key: "a"}
	return map[string]func() error{
		"put":     func() error { return second(d.Put(ctx, s, nil)) },
		"replace": func() error { return second(d.ReplaceFrom(ctx, s, nil)) },
		"mark":    func() error { return second(d.Mark(ctx, "s")) },
		"set":     func() error { return d.SetMark(ctx, "s", "1") },
		"gen":     func() error { return second(d.Generation(ctx)) },
		"after":   func() error { return second(d.After(ctx, 0, 1)) },
		"get":     func() error { return second(d.Get(ctx, []int64{1})) },
		"among": func() error {
			_, _, err := d.Among(ctx, nil, span)
			return err
		},
		"latest": func() error {
			_, _, err := d.Latest(ctx, span, 1)
			return err
		},
		"refs":   func() error { return second(d.Refs(ctx, "ab", 1)) },
		"around": func() error { return second(d.Around(ctx, 1, 1)) },
		"cited": func() error {
			return second(d.Cited(ctx, &cite.Ref{}))
		},
		"span": func() error { return second(d.Span(ctx, span, 1)) },
		"nearest": func() error {
			_, _, err := d.Nearest(ctx, at, span)
			return err
		},
		"names": func() error { return second(d.Names(ctx)) },
		"sizes": func() error { return second(serve.Sizes(ctx, d)) },
	}
}

// second is the error of a call that gives something with it.
func second[T any](_ T, err error) error { return err }

// base is a made up time.
var base = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

// said is a made up turn.
func said(text string) *vulturev1.Event {
	role := vulturev1.Role_ROLE_USER
	turn := vulturev1.Turn_builder{Role: &role, Texts: []string{text}}
	return vulturev1.Event_builder{Turn: turn.Build()}.Build()
}

// exists reports whether there is anything at a path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// with is the rig's server made again, with its parts changed.
func (r *rig) with(change func(*serve.Parts)) *serve.Server {
	config, answerer := configured(r.t, r.dir)
	r.answerer = answerer
	s := serve.NewForTest(config, func(context.Context) (
		serve.Parts, error) {
		parts := r.parts()
		change(&parts)
		return parts, nil
	})
	serve.SetClock(s, func() time.Time { return r.now }, r.sleep,
		func(time.Duration) <-chan time.Time { return r.ticks })
	return s
}

// TestNoDatabaseBehindAnyCall asks each thing of a database that is not
// there.
//
//	tests: database
//	behaviour: every call fails, saying so, when the database cannot open
//	anti-test of: TestCallsReachTheStore
//	ft:id=karl.serve.database.absent
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestNoDatabaseBehindAnyCall(t *testing.T) {
	t.Parallel()
	d := serve.NewOpening("postgres://karl@/x?host=/nonexistent")
	for name, call := range calls(t.Context(), d) {
		if err := call(); err == nil ||
			!strings.Contains(err.Error(), "/nonexistent") {
			t.Errorf("%s: %v", name, err)
		}
	}
	serve.Shut(d)
}

// TestCallsReachTheStore asks the two things nothing else here asks of a
// database that is there.
//
//	tests: database.Among, database.sizes
//	behaviour: passes a call on to the store once it is open
//	ft:id=karl.serve.database.reached
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestCallsReachTheStore(t *testing.T) {
	t.Parallel()
	<-serving
	d := serve.NewOpening(pgtest.Fresh(t))
	defer serve.Shut(d)
	ctx := t.Context()
	item := stream.Item{Key: "k", Time: base, Position: 1,
		Event: said("made up")}
	n, err := d.Put(ctx, stream.Session{Key: "a"}, []stream.Item{item})
	kept, _, other := d.Among(ctx, []int64{1}, stream.Span{})
	sizes, last := serve.Sizes(ctx, d)
	if n != 1 || err != nil || other != nil || last != nil ||
		len(kept) != 1 || sizes["sessions"] != 1 {
		t.Errorf("%d %v %v %v %v %v", n, err, other, last, kept, sizes)
	}
}

// TestAFollowThatFailsIsSaid has the index fail to follow once.
//
//	tests: keeper.pass
//	behaviour: says the index is failing, tries again, and then says so no more
//	ft:id=karl.serve.current.follow_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAFollowThatFailsIsSaid(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	follower := servemock.NewMockFollower(gomock.NewController(t))
	gomock.InOrder(
		follower.EXPECT().Follow(gomock.Any()).Return(errMade),
		follower.EXPECT().Follow(gomock.Any()).AnyTimes())
	r.Server = r.with(func(p *serve.Parts) { p.Follower = follower })
	r.start()
	r.rest()
	if s := r.status(); len(s.Trouble) != 1 || !s.Behind {
		t.Fatalf("got %+v", s)
	}
	r.pass()
	if s := r.status(); len(s.Trouble) != 0 || s.Behind {
		t.Errorf("got %+v", s)
	}
}

// TestWhatIsGoneIsForgotten lists a source that fails, then says nothing
// changed, and then that it is gone.
//
//	tests: group.take
//	behaviour: keeps a failure while nothing changes, and drops it when gone
//	ft:id=karl.serve.current.gone
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestWhatIsGoneIsForgotten(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.lists(r.source("bad", "!", 1))
	r.start()
	r.rest()
	r.listing = serve.Listing{Same: true}
	r.pass()
	kept := r.status().Failed
	r.lists()
	r.pass()
	if gone := r.status(); kept != 1 || gone.Failed != 0 || gone.Behind {
		t.Errorf("%d kept, then %+v", kept, gone)
	}
}

// TestStopWhileListing stops a server whose lister has not come back.
//
//	tests: keeper.listed, keeper.look
//	behaviour: stops without waiting for a listing that does not end
//	ft:id=karl.serve.current.stop_while_listing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestStopWhileListing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	listing, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	lister := servemock.NewMockLister(gomock.NewController(t))
	lister.EXPECT().List(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, bool) serve.Listing {
			close(listing)
			<-release
			return serve.Listing{}
		})
	r.Server = r.with(func(p *serve.Parts) {
		p.Listers = []serve.Lister{lister}
	})
	if err := r.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-listing
	r.stop()
}

// TestDatabaseLostWhileAnswering has the database go while a question is
// being answered.
//
//	tests: Server.work
//	behaviour: says the database is away when it goes during an answer
//	ft:id=karl.serve.answer.lost_during
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestDatabaseLostWhileAnswering(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).DoAndReturn(func(context.Context, serve.Karl,
		[]byte, serve.Currency) (serve.Given, error) {
		r.down = errMade
		return text(""), errors.New("a query failed")
	})
	r.start()
	r.rest()
	got := r.ask(`{}`)
	if !strings.Contains(got.Reason, "start Postgres") {
		t.Errorf("got %+v", got)
	}
}

// TestOneTooManyWaits fills every place and asks once more, then gives up.
//
//	tests: wait, Server.ask
//	behaviour: a question beyond the places waits, and can be given up
//	anti-test of: TestManyAtOnce
//	ft:id=karl.serve.answer.one_too_many
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=timing
//	ft:objective=none
//	added: 2026-12-23
func TestOneTooManyWaits(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	var working, asked sync.WaitGroup
	working.Add(serve.Busiest)
	var worked atomic.Int64
	release := make(chan struct{})
	r.answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).AnyTimes().DoAndReturn(
		func(context.Context, serve.Karl, []byte, serve.Currency) (
			serve.Given, error) {
			if worked.Add(1) <= serve.Busiest {
				working.Done()
			}
			<-release
			return text("done"), nil
		})
	r.start()
	r.rest()
	for range serve.Busiest {
		asked.Go(func() { r.ask(`{}`) })
	}
	working.Wait()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := r.client.Ask(ctx, []byte(`{}`)); err == nil {
		t.Error("answered beyond the places")
	}
	if n := worked.Load(); n != serve.Busiest {
		t.Error("worked on", n)
	}
	// Long enough for karl to see that the client has gone.
	time.Sleep(20 * time.Millisecond)
	close(release)
	asked.Wait()
}

// TestAShortLoadIsNotListedAgain has a session appear during a load that
// takes no time.
//
//	tests: keeper.work
//	behaviour: finishes a short load before listing what has appeared
//	anti-test of: TestNewerFirstDuringALongLoad
//	ft:id=karl.serve.current.short_load
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAShortLoadIsNotListedAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	first, last := r.source("first", "1", 2), r.source("last", "1", 1)
	arrives := r.source("arrives", "1", 3)
	items := first.Source.Items
	first.Source.Items = func(yield func(stream.Item, error) bool) {
		r.lists(first, last, arrives)
		items(yield)
	}
	r.lists(first, last)
	r.start()
	r.rest()
	wants(t, r.read, "first", "last")
	wants(t, r.pass(), "arrives")
}

// TestStartWhenAlreadyOver starts with a context already ended.
//
//	tests: Server.Start
//	behaviour: does not start, or take the folder, for an ended context
//	ft:id=karl.serve.answer.start_over
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestStartWhenAlreadyOver(t *testing.T) {
	t.Parallel()
	dir := folder(t)
	config, _ := configured(t, filepath.Join(dir, "karl"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := serve.NewForTest(config, nil).Start(ctx)
	if !errors.Is(err, context.Canceled) || exists(config.Dir) {
		t.Errorf("got %v", err)
	}
}

// TestAHomeThatCannotBeListed points a lister at what is no database.
//
//	tests: homeLister.List
//	behaviour: reports a home it cannot list, and lists nothing from it
//	ft:id=karl.serve.real.unlistable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAHomeThatCannotBeListed(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "crush.db")
	write(t, path, []byte("this is no database"))
	got := serve.NewHomeLister(serve.Home{Harness: "crush", Path: path}).
		List(t.Context(), true)
	if len(got.Sources) != 0 || len(got.Failures) != 1 ||
		got.Failures[0].Origin != path {
		t.Errorf("got %+v", got)
	}
}

// TestAnIndexThatCannotBeOpened puts a file where the index goes.
//
//	tests: real, Server.made
//	behaviour: says the index is failing, and answers that it is loading
//	ft:id=karl.serve.real.unopenable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAnIndexThatCannotBeOpened(t *testing.T) {
	t.Parallel()
	config := real(t)
	write(t, filepath.Join(config.Dir, "index"), []byte("in the way"))
	s, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	status, answer := finished(t, s, config.Dir)
	if len(status.Trouble) != 1 || !strings.Contains(answer, "loading") {
		t.Errorf("got %+v, %q", status, answer)
	}
}

// TestAnIndexThatCannotBeSaved takes away the right to write the index
// before karl stops.
//
//	tests: closing
//	behaviour: warns when what was followed cannot be saved
//	anti-test of: TestStoppingSavesTheIndex
//	ft:id=karl.serve.real.unsaved
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files;not-root
//	ft:objective=none
//	added: 2026-12-23
func TestAnIndexThatCannotBeSaved(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root writes anywhere")
	}
	config := real(t)
	first, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	finished(t, first, config.Dir)
	// Too little more to be saved as it is followed.
	config.Archives = append(config.Archives, imported(t, "a walrus answer"))
	var said strings.Builder
	config.Logger = slog.New(slog.NewTextHandler(&said, nil))
	s, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(config.Dir, "index")
	finishedThen(t, s, config.Dir, func() {
		if err := os.Chmod(index, 0o500); err != nil {
			t.Fatal(err)
		}
	})
	_ = os.Chmod(index, 0o700)
	if !strings.Contains(said.String(), "the index was not saved") {
		t.Errorf("said %s", said.String())
	}
}

// TestMemoryIsLetGoAfterALoad watches what is released as sources are
// stored, stay as they are, fail, and change.
//
//	tests: keeper.letGo
//	behaviour: releases once after storing, and not when nothing was stored
//	ft:id=karl.serve.current.let_go
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-23
func TestMemoryIsLetGoAfterALoad(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	released := 0
	r.Server = r.with(func(p *serve.Parts) {
		p.Release = func() { released++ }
	})
	kept := r.source("a", "1", 1)
	r.lists(kept)
	r.start()
	r.rest()
	got := []int{released}
	for _, listed := range [][]serve.Listed{
		{kept}, {kept, r.source("bad", "!", 2)}, {r.source("a", "2", 1)},
	} {
		r.lists(listed...)
		r.pass()
		got = append(got, released)
	}
	if want := []int{1, 1, 1, 2}; !slices.Equal(got, want) {
		t.Errorf("released %v, want %v", got, want)
	}
}

// TestASourceThatKeepsChangingStarvesNoOne has the newest source take long
// enough to be listed again, and change each time it is read.
//
//	tests: keeper.queue
//	behaviour: reads every source though the newest is slow and keeps changing
//	ft:id=karl.serve.current.no_starving
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-by=TestNewerFirstDuringALongLoad
//	added: 2026-12-23
func TestASourceThatKeepsChangingStarvesNoOne(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	a, b := r.source("a", "1", 2), r.source("b", "1", 1)
	version := 0
	var live func() serve.Listed
	live = func() serve.Listed {
		version++
		big := r.source("big", fmt.Sprint(version), 9)
		items := big.Source.Items
		big.Source.Items = func(yield func(stream.Item, error) bool) {
			// It has changed by the time it has been read, a few times.
			if version < 4 {
				r.lists(live(), a, b)
			}
			r.now = r.now.Add(time.Hour)
			items(yield)
		}
		return big
	}
	r.lists(live(), a, b)
	r.start()
	r.rest()
	if len(r.read) < 3 || !slices.Equal(r.read[:3], []string{"big", "a", "b"}) {
		t.Errorf("read %q", r.read)
	}
}
