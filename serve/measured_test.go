// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package serve_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/serve/servemock"
	"github.com/uber-go/tally/v4"
	"go.uber.org/mock/gomock"
)

// named are the names of the times in a scope that begin so.
func named(scope tally.TestScope, start string) []string {
	var got []string
	for id := range maps.Keys(scope.Snapshot().Histograms()) {
		if strings.HasPrefix(id, start) {
			got = append(got, id)
		}
	}
	slices.Sort(got)
	return got
}

// TestAnswersAndPassesAreTimed starts a server under a gatherer, lets it
// make a pass and asks it a question, as a harness.
//
//	tests: Server.Start, Client.As, Client.Ask
//	behaviour: times each stage of a pass and an answer, and counts its bytes
//	ft:id=karl.serve.measured.timed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestNothingIsSaidUnmeasured
//	added: 2026-12-23
func TestAnswersAndPassesAreTimed(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.says("here")
	r.lists(r.source("one", "1", 1))
	scope := tally.NewTestScope("", nil)
	g := measure.New(measure.Config{Scope: scope})
	if err := r.Start(measure.With(t.Context(), g)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.stop)
	r.rest()
	as := r.client.As(" Claude Code/2 ")
	if _, err := as.Ask(t.Context(), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	timedAs(t, scope)
}

// timedAs checks the names a pass and an answer were timed under.
func timedAs(t *testing.T, scope tally.TestScope) {
	t.Helper()
	const tag = "+harness=claude-code-2"
	want := []string{"serve.answer" + tag, "serve.answer/wait" + tag,
		"serve.answer/work" + tag, "serve.answer/write" + tag}
	if got := named(scope, "serve.answer"); !slices.Equal(got, want) {
		t.Errorf("an answer was timed as %q", got)
	}
	want = []string{"serve.pass+", "serve.pass/collect+",
		"serve.pass/follow+", "serve.pass/list+"}
	if got := named(scope, "serve.pass"); !slices.Equal(got, want) {
		t.Errorf("a pass was timed as %q", got)
	}
	counts := scope.Snapshot().Counters()
	for name, n := range map[string]int64{
		"serve.answer:bytes" + tag: 4, "serve.pass:sources+": 1} {
		if c := counts[name]; c == nil || c.Value() != n {
			t.Errorf("%s is %v, want %d", name, c, n)
		}
	}
}

// booked is a rig with a book to read, and its mock.
func booked(t *testing.T) (*rig, *servemock.MockBook) {
	book := servemock.NewMockBook(gomock.NewController(t))
	r := newRig(t, func(c *serve.Config) { c.Book = book })
	r.start()
	r.rest()
	return r, book
}

// TestSlowAndStatsAreRead asks over the socket for what was measured.
//
//	tests: Client.Slow, Client.Stats, Server
//	behaviour: gives the slow ones and two weeks of stats with their sizes
//	ft:id=karl.serve.measured.read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestSlowAndStatsAreRead(t *testing.T) {
	t.Parallel()
	r, book := booked(t)
	ctx, week := gomock.Any(), 7*24*time.Hour
	end := r.now.Add(time.Minute)
	book.EXPECT().Slow(ctx, r.now.Add(-2*time.Hour), 4).
		Return([]measure.Story{{Name: "made.up"}}, nil)
	book.EXPECT().Stats(ctx, r.now.Add(-week), end).
		Return([]measure.Stat{{Name: "this"}}, nil)
	book.EXPECT().Stats(ctx, r.now.Add(-2*week), r.now.Add(-week)).
		Return([]measure.Stat{{Name: "last"}}, nil)
	book.EXPECT().SizesAt(ctx, end).Return(map[string]int64{"n": 2}, nil)
	book.EXPECT().SizesAt(ctx, r.now.Add(-week)).
		Return(map[string]int64{"n": 1}, nil)
	slow, err := r.client.Slow(t.Context(), 2, 4)
	if err != nil || len(slow.Stories) != 1 || slow.Reason != "" {
		t.Fatalf("slow %+v, %v", slow, err)
	}
	got, err := r.client.Stats(t.Context())
	if err != nil || got.This[0].Name != "this" || got.Last[0].Name != "last" ||
		got.Size["n"] != 2 || got.Then["n"] != 1 || got.Reason != "" {
		t.Fatalf("stats %+v, %v", got, err)
	}
}

// TestAFailedReadSaysWhy has the book fail.
//
//	tests: Client.Slow, Client.Stats
//	behaviour: gives the reason when what was measured cannot be read
//	anti-test of: TestSlowAndStatsAreRead
//	ft:id=karl.serve.measured.read_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAFailedReadSaysWhy(t *testing.T) {
	t.Parallel()
	r, book := booked(t)
	any := gomock.Any()
	book.EXPECT().Slow(any, any, any).Return(nil, errMade)
	book.EXPECT().Stats(any, any, any).Times(2).Return(nil, errMade)
	book.EXPECT().SizesAt(any, any).Times(2).Return(nil, nil)
	slow, err := r.client.Slow(t.Context(), 1, 1)
	got, other := r.client.Stats(t.Context())
	if err != nil || other != nil {
		t.Fatal(err, other)
	}
	if !strings.Contains(slow.Reason, errMade.Error()) ||
		!strings.Contains(got.Reason, errMade.Error()) {
		t.Errorf("slow %q, stats %q", slow.Reason, got.Reason)
	}
}

// TestNothingIsSaidUnmeasured asks a server with no book.
//
//	tests: Client.Slow, Client.Stats
//	behaviour: says karl is not measuring when there is no book
//	ft:id=karl.serve.measured.no_book
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestNothingIsSaidUnmeasured(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.start()
	r.rest()
	slow, err := r.client.Slow(t.Context(), 1, 1)
	got, other := r.client.Stats(t.Context())
	if err != nil || other != nil ||
		slow.Reason != "karl is not measuring" || got.Reason != slow.Reason {
		t.Fatal(slow, err, got, other)
	}
}

// TestSizes asks a server what it holds, before it has loaded, once it has,
// and when the store cannot say.
//
//	tests: Server.Sizes
//	behaviour: says what karl holds once loaded, the search index too
//	ft:id=karl.serve.measured.sizes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestSizes(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := context.Background()
	if got, err := r.Sizes(ctx); err == nil {
		t.Fatalf("before loading it gave %v", got)
	}
	r.start()
	r.rest()
	got, err := r.Sizes(ctx)
	want := map[string]int64{"events": 3, "bytes.search-index": 5,
		"search.segments": 2}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	r.down = errMade
	if _, err := r.Sizes(ctx); err == nil {
		t.Error("a store that could not count was believed")
	}
}

// TestStatusRereading asks what karl is doing while part of its index is
// being read again, and once it has been.
//
//	tests: Server.Status
//	behaviour: karl state says answers may miss matches while it is so
//	ft:id=karl.serve.measured.rereading
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestStatusRereading(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.rereading.Store(true)
	r.start()
	r.rest()
	said := r.status().Trouble
	if len(said) != 1 || said[0] != "part of the search index is being "+
		"read again; answers may miss matches until it is done" {
		t.Errorf("said %q", said)
	}
	r.rereading.Store(false)
	if said := r.status().Trouble; len(said) > 0 {
		t.Errorf("said %q once it was read", said)
	}
}
