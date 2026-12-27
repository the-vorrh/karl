// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/archive"
	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/vulture/cite"
	"github.com/the-vorrh/vulture/generate"
	"go.uber.org/mock/gomock"
)

// TestMain runs the tests beside a Postgres of their own, which starts
// while the tests that need none are running.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.serve.real.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated
//	ft:objective=none
//	added: 2026-12-22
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

// serving is closed once Postgres has started.
var serving = make(chan struct{})

// write puts a file, making its directory.
func write(t *testing.T, path string, body []byte) {
	t.Helper()
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = os.WriteFile(path, body, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// claudeHome makes a projects directory with so many made up sessions, no
// two saying the same, so that none stands in for another that is lost.
func claudeHome(t *testing.T, sessions int) serve.Home {
	t.Helper()
	root := t.TempDir()
	for i := range sessions {
		body, err := generate.Scenario("tools", generate.Plain(uint64(i+1)))
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("made-up-%d.jsonl", i)

		write(t, filepath.Join(root, "-made-up", name), body)
	}
	return serve.Home{Harness: "claude", Path: root}
}

// imported makes an archive directory holding one conversation.
func imported(t *testing.T, words string) archive.Dir {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "01-window.md"), []byte(
		"<!-- window 1 (2020-01-01T00:00:00Z -- 2020-01-01T00:00:00Z): "+
			"ChatGPT conversation conv-a, made up. -->\n\n"+
			"### 2020-01-01T00:00:00  OPERATOR\n\n"+words+"\n\n"))
	return archive.Dir{Path: dir, Name: "made-up"}
}

// seeking answers every question by searching for quokka.
func seeking(t *testing.T, config *serve.Config) {
	t.Helper()
	_, answerer := configured(t, config.Dir)
	answerer.EXPECT().Answer(gomock.Any(), gomock.Any(), gomock.Any(),
		gomock.Any()).AnyTimes().DoAndReturn(func(ctx context.Context,
		karl serve.Karl, _ []byte, _ serve.Currency) (
		serve.Given, error) {
		said, err := everything(ctx, karl)
		return text(said), err
	})
	config.Answerer = answerer
}

// everything says how much karl holds, by each way there is of asking.
func everything(ctx context.Context, karl serve.Karl) (string, error) {
	found, err := karl.Find(ctx, "quokka", stream.Span{}, 5)
	all, spanErr := karl.Span(ctx, stream.Span{Subs: true}, 1<<20)
	if err = errors.Join(err, spanErr); err != nil || len(all) == 0 {
		return "", errors.Join(err, errors.New("nothing is held"))
	}
	one := all[0]
	names, e1 := karl.Names(ctx)
	got, e2 := karl.Get(ctx, []int64{one.ID})
	short, e3 := karl.Refs(ctx, one.Ref[:12], 5)
	near, e4 := karl.Around(ctx, one.ID, 1)
	ref, e5 := cite.Parse("0a1b2c3d:1")
	_, e6 := karl.Cited(ctx, ref)
	latest, _, e7 := karl.Latest(ctx, stream.Span{}, 3)
	before, _, e8 := karl.Nearest(ctx, time.Now(), stream.Span{})
	if errors.Is(e6, store.ErrNotFound) {
		e6 = nil
	}
	if len(got) != 1 || len(short) != 1 || len(near) == 0 ||
		len(latest) != 3 || before == nil {
		return "", errors.New("a way of asking gave nothing")
	}
	return fmt.Sprint(found.Total, len(names), len(all)),
		errors.Join(e1, e2, e3, e4, e5, e6, e7, e8)
}

// held counts the events that the sources of a config hold.
func held(t *testing.T, config serve.Config) int {
	t.Helper()
	listers := []serve.Lister{serve.NewHomeLister(config.Homes[0]),
		serve.NewArchiveLister(config.Archives)}
	keys := map[string]bool{}
	for _, lister := range listers {
		for _, l := range lister.List(t.Context(), true).Sources {
			for item, err := range l.Source.Items {
				if err != nil {
					t.Fatal(err)
				}
				keys[item.Key] = true
			}
		}
	}
	return len(keys)
}

// real is a config over a new database and made up homes.
func real(t *testing.T) serve.Config {
	t.Helper()
	<-serving
	config, _ := configured(t, folder(t))
	config.Database = pgtest.Fresh(t)
	config.Homes = []serve.Home{claudeHome(t, 2),
		{Harness: "codex", Path: filepath.Join(t.TempDir(), "absent")}}
	config.Archives = []archive.Dir{imported(t, "a quokka question")}
	seeking(t, &config)
	return config
}

// finished starts a server and waits for it to have been through
// everything, then gives its status and what it answers, and stops it.
func finished(t *testing.T, s *serve.Server, dir string) (
	serve.Status, string,
) {
	t.Helper()
	return finishedThen(t, s, dir, func() {})
}

// finishedThen is finished, doing something before karl is stopped.
func finishedThen(
	t *testing.T, s *serve.Server, dir string, then func(),
) (serve.Status, string) {
	t.Helper()
	passed := make(chan struct{})
	var once sync.Once
	serve.SetClock(s, time.Now,
		func(ctx context.Context, _ time.Duration) {
			once.Do(func() { close(passed) })
			<-ctx.Done()
		}, time.After)
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-passed
	client := serve.NewClient(dir)
	status, err := client.Status(t.Context())
	reply, other := client.Ask(t.Context(), []byte(`{}`))
	if err != nil || other != nil {
		t.Fatal(err, other)
	}
	then()
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	return status, reply.Answer + reply.Reason
}

// halfway is a source that gives one item, says so, and gives the rest only
// once ctx has ended.
func halfway(
	ctx context.Context, s stream.Source, reached chan struct{},
) stream.Source {
	items := s.Items
	s.Items = func(yield func(stream.Item, error) bool) {
		n := 0
		for item, err := range items {
			if !yield(item, err) {
				return
			}
			if n++; n == 1 {
				close(reached)
				<-ctx.Done()
			}
		}
	}
	return s
}

// stopped runs a server until it is part way through collecting its second
// source, and stops it there.
func stopped(t *testing.T, config serve.Config) {
	t.Helper()
	s, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	reached, count := make(chan struct{}), 0
	serve.Wrap(s, func(parts serve.Parts) serve.Parts {
		collects := parts.Collect
		parts.Collect = func(ctx context.Context,
			src iter.Seq2[stream.Source, error]) (collect.Report, error) {
			if count++; count != 2 {
				return collects(ctx, src)
			}
			return collects(ctx, func(
				yield func(stream.Source, error) bool) {
				for source, err := range src {
					yield(halfway(ctx, source, reached), err)
				}
			})
		}

		return parts
	})
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-reached
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// TestStoppedPartWay stops a load in the middle and starts again, and wants
// everything the sources hold to be there.
//
//	tests: Server, New
//	behaviour: loses nothing when stopped part way through a load
//	ft:id=karl.serve.real.stopped_part_way
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestStopWithinItsDeadline
//	added: 2026-12-22
func TestStoppedPartWay(t *testing.T) {
	t.Parallel()
	config := real(t)
	stopped(t, config)
	s, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	status, resumed := finished(t, s, config.Dir)
	// The names are events too, and Span gives them.
	want := fmt.Sprintf("1 1 %d", held(t, config))
	if resumed != want ||
		status.Waiting != 0 || status.Failed != 1 || status.IndexBytes == 0 ||
		status.FreeBytes == 0 ||
		status.Failures[0].Origin != config.Homes[1].Path {
		t.Fatalf("%q, want %q, %+v", resumed, want, status)

	}
}

// TestNoDatabaseThere starts the real parts with nowhere to connect.
//
//	tests: New, Server.Start
//	behaviour: starts without its database and says what to do
//	ft:id=karl.serve.real.no_database_there
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestNoDatabaseThere(t *testing.T) {
	t.Parallel()
	config, _ := configured(t, folder(t))
	config.Database = "postgres://karl@/x?host=" + folder(t)
	s, err := serve.New(config)
	if err != nil {
		t.Fatal(err)
	}
	status, answer := finished(t, s, config.Dir)
	if !strings.Contains(answer, "start Postgres") || !status.Behind ||
		!status.Current.IsZero() || len(status.Trouble) != 1 {
		t.Fatalf("%q, %+v", answer, status)
	}
}

// TestHomeListing lists a home, gives an unchanged session the source it
// had, and says when a home cannot be listed.
//
//	tests: homeLister.List
//	behaviour: keeps the source of a session that has not changed
//	ft:id=karl.serve.real.home_listing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestHomeListing(t *testing.T) {
	t.Parallel()
	home := claudeHome(t, 2)
	lister := serve.NewHomeLister(home)
	first := lister.List(t.Context(), true)
	grown := filepath.Join(home.Path, "-made-up", "made-up-0.jsonl")
	file, err := os.OpenFile(grown, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString("{}\n")
	_ = file.Close()
	second := lister.List(t.Context(), false)
	if err != nil || len(first.Sources) != 2 || len(second.Sources) != 2 {
		t.Fatal(err, first, second)
	}
	same := 0
	for i := range first.Sources {
		if first.Sources[i].Source.Stamp == second.Sources[i].Source.Stamp {
			same++
		}
	}
	gone := serve.NewHomeLister(serve.Home{Harness: "codex",
		Path: home.Path + "-gone"}).List(t.Context(), true)
	if same != 1 || len(gone.Sources) != 0 || len(gone.Failures) != 1 {
		t.Fatalf("%d the same, %+v", same, gone)
	}
}

// TestArchiveListing reads the archive again only when a file in it
// changes, or when asked afresh.
//
//	tests: archiveLister.List
//	behaviour: reads the archive again only when a file changes
//	ft:id=karl.serve.real.archive_listing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-22
func TestArchiveListing(t *testing.T) {
	t.Parallel()
	dir := imported(t, "words")
	lister := serve.NewArchiveLister([]archive.Dir{dir})
	if got := lister.List(t.Context(), true); len(got.Sources) != 1 {
		t.Fatalf("got %+v", got)
	}
	if !lister.List(t.Context(), false).Same ||
		lister.List(t.Context(), true).Same {
		t.Fatal("wrong about what is the same")
	}
	write(t, filepath.Join(dir.Path, "02-window.md"), []byte("junk"))
	got := lister.List(t.Context(), false)
	if got.Same || len(got.Failures) != 1 || len(got.Sources) != 0 ||
		got.Failures[0].Origin != "archive" {
		t.Fatalf("got %+v", got)
	}
}

// TestStoppingSavesTheIndex adds one short conversation, too little to be
// saved as it is followed, and stops.
//
//	tests: Server.Stop, New
//	behaviour: what was followed and not yet written is saved on stopping
//	ft:id=karl.serve.real.stopping_saves
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestStoppingSavesTheIndex(t *testing.T) {
	t.Parallel()
	config := real(t)
	var saved [2]string
	for i := range saved {
		s, err := serve.New(config)
		if err != nil {
			t.Fatal(err)
		}
		finished(t, s, config.Dir)
		index, err := os.ReadFile(
			filepath.Join(config.Dir, "index", "MANIFEST"))
		if err != nil {
			t.Fatal(err)
		}
		saved[i] = string(index)
		config.Archives = append(config.Archives,
			imported(t, "a walrus answer"))
	}
	if saved[0] == saved[1] {
		t.Error("the index is as it was before the last conversation")
	}
}
