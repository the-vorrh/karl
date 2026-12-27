// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/stream"
)

// wants compares what was read.
func wants(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("read %q, want %q", got, want)
	}
}

// TestOnlyWhatChanged checks newest first, then only what changed.
//
//	tests: Server
//	behaviour: reads newest first, then only what has changed
//	ft:id=karl.serve.current.only_what_changed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	old, newer := r.source("old", "1", 1), r.source("new", "1", 2)
	r.lists(old, newer, r.source("none", "", 0))
	r.start()
	r.rest()
	wants(t, r.read, "new", "old", "none")
	wants(t, r.pass(), "none")
	r.lists(r.source("old", "2", 3), newer)
	wants(t, r.pass(), "old")
	s := r.status()
	if s.Behind || s.Current.IsZero() || s.Read != 5 || s.Waiting != 0 {
		t.Fatalf("got %+v", s)
	}
}

// origins are where the failures are.
func origins(s serve.Status) (got []string) {
	for _, f := range s.Failures {
		got = append(got, f.Origin)
	}
	return got
}

// TestOneBadSource checks that a source and a listing that fail stop
// nothing, are told with why, and are not tried again until they change.
//
//	tests: Server
//	behaviour: goes on past a source that fails, and says which and why
//	ft:id=karl.serve.current.one_bad_source
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestOneBadSource(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.lists(r.source("bad", "!", 3), r.source("good", "1", 1))
	r.listing.Failures = []serve.Failure{{Origin: "home", Reason: "gone"}}
	r.start()
	r.rest()
	wants(t, r.read, "bad", "good")
	wants(t, r.pass())
	s := r.status()
	if !slices.Equal(origins(s), []string{"bad", "home"}) || s.Failed != 2 ||
		!strings.Contains(s.Failures[0].Reason, errMade.Error()) ||
		!s.Behind || s.Current.IsZero() {
		t.Fatalf("got %+v", s)
	}
	r.lists(r.source("bad", "2", 3), r.source("good", "1", 1))
	wants(t, r.pass(), "bad")
	if s := r.status(); s.Behind || s.Failed != 0 {
		t.Fatalf("got %+v", s)
	}
}

// TestDatabaseAway checks growing pauses, what is said meanwhile, and that
// work goes on when the database is back.
//
//	tests: Server
//	behaviour: waits longer and longer for the database, and says why
//	anti-test of: TestOnlyWhatChanged
//	ft:id=karl.serve.current.database_away
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestDatabaseAway(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.lists(r.source("a", "1", 1))
	r.down = errMade
	r.start()
	var pauses []time.Duration
	for range 8 {
		pauses = append(pauses, r.rest())
		s := r.status()
		if len(r.read) != 0 || !s.Behind || len(s.Trouble) != 1 ||
			!strings.Contains(s.Why, "start Postgres") {
			t.Fatalf("got %+v", s)
		}
		if len(pauses) == 8 {
			r.down = nil
		}
		r.wake <- struct{}{}
	}
	for i, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		if pauses[i] != want*time.Second {
			t.Fatalf("pauses %v", pauses)
		}
	}
	after := r.rest()
	s := r.status()
	if after != 30*time.Second || s.Behind || len(r.read) != 1 {
		t.Fatalf("back: paused %v, %+v", after, s)
	}
}

// TestLowDisk collects nothing while there is too little room, and still
// follows and answers.
//
//	tests: Server
//	behaviour: stops collecting on a nearly full disk and still answers
//	ft:id=karl.serve.current.low_disk
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestOnlyWhatChanged
//	added: 2026-12-22
func TestLowDisk(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.lists(r.source("a", "1", 1))
	r.free = limit - 1
	r.says("found")
	r.start()
	r.rest()
	s, reply := r.status(), r.ask(`{}`)
	if len(r.read) != 0 || r.follows == 0 || reply.Answer != "found" ||
		!reply.As.Behind || !strings.Contains(s.Why, "disk") ||
		s.Doing != "paused for disk space" || s.FreeBytes != limit-1 ||
		s.MinFree != limit {
		t.Fatalf("read %v, %+v, %+v", r.read, s, reply)
	}
	r.free = limit
	wants(t, r.pass(), "a")
}

// TestNewerFirstDuringALongLoad checks that a load looks again, and takes
// what has appeared before what is older.
//
//	tests: Server
//	behaviour: takes what appears during a long load before older work
//	ft:id=karl.serve.current.newer_first_during_a_long_load
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestNewerFirstDuringALongLoad(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	first, last := r.source("first", "1", 2), r.source("last", "1", 1)
	arrives := r.source("arrives", "1", 3)
	items := first.Source.Items
	first.Source.Items = func(yield func(stream.Item, error) bool) {
		r.lists(first, last, arrives)
		r.now = r.now.Add(time.Hour)
		items(yield)
	}
	r.lists(first, last)
	r.start()
	r.rest()
	wants(t, r.read, "first", "arrives", "last")
}

// long is a source of a hundred items, each taking a hundredth of a second
// of the rig's time.
func (r *rig) long() serve.Listed {
	big := r.source("big", "1", 1)
	big.Source.Items = func(yield func(stream.Item, error) bool) {
		for range 100 {
			r.now = r.now.Add(10 * time.Millisecond)
			if !yield(stream.Item{Key: "k"}, nil) {
				return
			}
		}
	}
	return big
}

// TestRests checks that rests are in proportion to work, between the items
// of one source.
//
//	tests: Server
//	behaviour: rests between items in proportion to the work done
//	ft:id=karl.serve.current.rests
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-22
func TestRests(t *testing.T) {
	t.Parallel()
	for rest, want := range map[float64]time.Duration{
		0.5: 500 * time.Millisecond, -1: 0,
	} {
		var rested time.Duration
		r := newRig(t)
		config, _ := configured(t, r.dir)
		config.Timing.Rest = rest
		s := serve.NewForTest(config, func(context.Context) (
			serve.Parts, error) {
			return r.parts(), nil
		})
		finished := make(chan struct{})
		serve.SetClock(s, func() time.Time { return r.now },
			func(ctx context.Context, d time.Duration) {
				if d >= 30*time.Second {
					close(finished)
					<-ctx.Done()
					return
				}
				rested, r.now = rested+d, r.now.Add(d)
			}, func(time.Duration) <-chan time.Time { return nil })
		r.lists(r.long())
		r.Server = s
		r.start()
		<-finished
		if rested != want {
			t.Errorf("rest %v: rested %v, want %v", rest, rested, want)
		}
		r.stop()
	}
}

// TestARestIsShort reads an item that took very long, and rests less than
// is owed, so that a transaction is not left idle until it is ended.
//
//	tests: Server
//	behaviour: never rests long enough for the database to end a replace
//	anti-test of: TestRests
//	ft:id=karl.serve.current.rest_is_short
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestARestIsShort(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *serve.Config) { c.Timing.Rest = 0.25 })
	slow := r.source("slow", "1", 1)
	slow.Source.Items = func(yield func(stream.Item, error) bool) {
		r.now = r.now.Add(5 * time.Minute)
		yield(stream.Item{Key: "k"}, nil)
	}
	r.lists(slow)
	r.start()
	if rested := r.rest(); rested != 10*time.Second {
		t.Errorf("rested %v", rested)
	}
}

// TestFollowsDuringALoad brings the index up to the store while a source is
// still being collected, so that a long load can be searched.
//
//	tests: Server
//	behaviour: has the index follow while a long load goes on
//	ft:id=karl.serve.current.follows_during_a_load
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestFollowsDuringALoad(t *testing.T) {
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
	r.ticks <- time.Time{}
	<-r.followed
	close(release)
	r.rest()
}

// TestStoreFailsDuringAPass keeps what waits when the store stops taking
// writes, and reads it once the store is well.
//
//	tests: Server
//	behaviour: keeps a source waiting when the store will not take writes
//	ft:id=karl.serve.current.store_fails_during_a_pass
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestStoreFailsDuringAPass(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.lists(r.source("a", "1", 1))
	r.refused = errMade
	r.start()
	if pause := r.rest(); pause != time.Second {
		t.Fatal(pause)
	}
	s := r.status()
	if s.Waiting != 1 || s.Read != 0 || !strings.Contains(s.Why, "database") {
		t.Fatalf("got %+v", s)
	}
	r.refused = nil
	wants(t, r.pass(), "a")
	if s := r.status(); s.Waiting != 0 || s.Read != 1 || s.Behind {
		t.Fatalf("got %+v", s)
	}
}

// TestFolderThatCannotBeMade is an error from Start.
//
//	tests: Server.Start
//	behaviour: fails to start where its folder cannot be made
//	ft:id=karl.serve.current.folder_that_cannot_be_made
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestFolderThatCannotBeMade(t *testing.T) {
	t.Parallel()
	dir := folder(t)
	write(t, dir+"/file", nil)
	config, _ := configured(t, dir+"/file/karl")
	if err := serve.NewForTest(config, nil).Start(t.Context()); err == nil {
		t.Fatal("started")
	}
}
