// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/recall/recallmock"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// atOnce is how many tests run together unless -parallel says. They mostly
// wait for Postgres, so the processors are not what should set it.
const atOnce = "12"

// TestMain runs the tests beside a Postgres of their own. The child that
// only holds a lock needs none.
//
//	tests: pgtest.Start
//	behaviour: runs the package's tests beside a throwaway Postgres
//	ft:id=karl.recall.helpers.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;env-gated;postgres
//	ft:objective=none
//	ft:no-antitest=harness
//	added: 2026-12-22
func TestMain(m *testing.M) {
	flag.Parse()
	asked := false
	flag.Visit(func(f *flag.Flag) {
		asked = asked || f.Name == "test.parallel"
	})
	if !asked {
		_ = flag.Set("test.parallel", atOnce)
	}
	stop := func() {}
	if os.Getenv(holder) == "" {
		stop = pgtest.Start()
	}
	code := m.Run()
	stop()
	os.Exit(code)
}

//go:generate go tool mockgen -package recallmock -destination recallmock/store.go . Store

// base is a made up moment that fixtures count from.

var base = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// of is a turn of a kind with these words.
func of(kind vulturev1.TurnKind, text string) *vulturev1.Event {
	role := vulturev1.Role_ROLE_USER
	return vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Role: &role, Kind: &kind, Texts: []string{text},
	}.Build()}.Build()
}

// turn is what a person typed.
func turn(text string) *vulturev1.Event {
	return of(vulturev1.TurnKind_TURN_KIND_TYPED, text)
}

// call is a tool call with this input.
func call(tool, input string) *vulturev1.Event {
	return vulturev1.Event_builder{Call: vulturev1.Call_builder{
		Tool: &tool, Input: &input}.Build()}.Build()
}

// past is a real store being written to, and what each session holds, so
// that events can be taken out of it again.
type past struct {
	t     testing.TB
	url   string
	store *store.Store
	held  map[string][]stream.Item
	n     int
}

// emptied is a past with nothing in it yet.
func emptied(t testing.TB) *past {
	t.Helper()
	url := pgtest.Fresh(t)
	s, err := store.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	held := map[string][]stream.Item{}
	return &past{t: t, url: url, store: s, held: held}
}

// item is an event under the next key, at a time.
func (p *past) item(at time.Time, e *vulturev1.Event) stream.Item {
	p.n++
	return stream.Item{Key: fmt.Sprintf("e%d", p.n), Time: at,
		Position: int64(p.n), Event: e}
}

// give puts items into a session.
func (p *past) give(key string, items ...stream.Item) {
	p.t.Helper()
	p.held[key] = append(p.held[key], items...)
	_, err := p.store.Put(context.Background(), session(key, ""), items)
	if err != nil {
		p.t.Fatal(err)
	}
}

// in puts turns of the words into a session, each an hour after the last,
// so that each is a moment.
func (p *past) in(key string, words ...string) {
	p.t.Helper()
	items := make([]stream.Item, len(words))
	for i, w := range words {
		at := base.Add(time.Duration(p.n+1) * time.Hour)
		items[i] = p.item(at, turn(w))
	}
	p.give(key, items...)
}

// put is in, for the session most tests use.
func (p *past) put(words ...string) {
	p.t.Helper()
	p.in("one", words...)
}

// hold puts one event at a time into each of the sessions in turn.
func (p *past) hold(
	at time.Time, e *vulturev1.Event, sessions ...string,
) {
	p.t.Helper()
	item := p.item(at, e)
	for _, key := range sessions {
		p.give(key, item)
	}
}

// add is an event of any sort, an hour after the last.
func (p *past) add(e *vulturev1.Event) {
	p.t.Helper()
	p.hold(base.Add(time.Duration(p.n+1)*time.Hour), e, "one")
}

// replace makes a session hold exactly the items.
func (p *past) replace(key string, items []stream.Item) {
	p.t.Helper()
	p.held[key] = items
	err := p.store.Replace(context.Background(), session(key, ""), items)
	if err != nil {
		p.t.Fatal(err)
	}
}

// drop takes events out of every session that holds them.
func (p *past) drop(keys ...string) {
	p.t.Helper()
	for key, items := range p.held {
		kept := slices.DeleteFunc(slices.Clone(items),
			func(i stream.Item) bool { return slices.Contains(keys, i.Key) })
		if len(kept) != len(items) {
			p.replace(key, kept)
		}
	}
}

// generation is the store's now.
func (p *past) generation() int64 {
	p.t.Helper()
	n, err := p.store.Generation(context.Background())
	if err != nil {
		p.t.Fatal(err)
	}
	return n
}

// spoil damages every block of one session.
func (p *past) spoil(key string) {
	p.t.Helper()
	pgtest.Execute(p.t, p.url, `UPDATE blocks SET size = size + 1
		WHERE sid = (SELECT sid FROM sessions
		WHERE key = convert_to('`+key+`', 'UTF8'))`)
}

// hooks is what a test does around what a follower or a search asks of a
// store. Any may be nil.
type hooks struct {
	// after comes before a read, and can fail it.
	after func(id int64, kinds []stream.Kind) error
	// get comes before events are read by id.
	get func()
	// standing and holdings come before those are read, and can fail them;
	// held comes after holdings have been.
	standing, holdings func() error
	held               func()
}

// over is a store that answers as s does, with the hooks around it.
func (h hooks) over(t testing.TB, s *store.Store) *recallmock.MockStore {
	m := recallmock.NewMockStore(gomock.NewController(t))
	any := gomock.Any()
	m.EXPECT().Generation(any).AnyTimes().DoAndReturn(s.Generation)
	m.EXPECT().Get(any, any).AnyTimes().DoAndReturn(
		func(ctx context.Context, ids []int64) ([]store.Stored, error) {
			if h.get != nil {
				h.get()
			}
			return s.Get(ctx, ids)
		})
	m.EXPECT().Latest(any, any, any).AnyTimes().DoAndReturn(s.Latest)
	m.EXPECT().After(any, any, any, any).AnyTimes().DoAndReturn(
		func(ctx context.Context, id int64, limit int,
			kinds ...stream.Kind) ([]store.Stored, error) {
			if h.after != nil {
				if err := h.after(id, kinds); err != nil {
					return nil, err
				}
			}
			return s.After(ctx, id, limit, kinds...)
		})
	h.holders(m, s)
	return m
}

// before runs a hook that can fail a read, if there is one.
func before(hook func() error) error {
	if hook == nil {
		return nil
	}
	return hook()
}

// holders has the mock answer for who holds what.
func (h hooks) holders(m *recallmock.MockStore, s *store.Store) {
	any := gomock.Any()
	m.EXPECT().Standing(any).AnyTimes().DoAndReturn(
		func(ctx context.Context) ([]store.Standing, error) {
			if err := before(h.standing); err != nil {
				return nil, err
			}
			return s.Standing(ctx)
		})
	m.EXPECT().Holdings(any, any).AnyTimes().DoAndReturn(
		func(ctx context.Context, sids []int64) (
			map[int64][]int64, error) {
			if err := before(h.holdings); err != nil {
				return nil, err
			}
			got, err := s.Holdings(ctx, sids)
			if h.held != nil {
				h.held()
			}
			return got, err
		})
}

// hourly is a clock that is an hour later each time it is read, so that
// every follow that changed anything is due to be saved.
func hourly() func() time.Time {
	var hours atomic.Int64
	return func() time.Time {
		return base.Add(time.Duration(hours.Add(1)) * time.Hour)
	}
}

// unflushed leaves a file to the system, and still fails one that is not
// open.
func unflushed(f *os.File) error {
	_, err := f.Stat()
	return err
}

// opened opens an index of a store at path, saved by every follow.
func opened(t testing.TB, s Store, path string) *Recall {
	t.Helper()
	r, err := Open(context.Background(), s, path, Clock(hourly()))
	if err != nil {
		t.Fatal(err)
	}
	// Putting each save on the disk took a third of the suite's time, and
	// nothing here outlives it.
	r.syncer = unflushed
	return r
}

// follow catches up, which must work.
func follow(t testing.TB, r *Recall) {
	t.Helper()
	if err := r.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// asked searches a span.
func asked(
	t testing.TB, r *Recall, query string, span stream.Span, limit int,
) Answer {
	t.Helper()
	a, err := r.Find(context.Background(), query, span, limit)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// everywhere is the span that leaves nothing out but subagents.
var everywhere stream.Span

// find searches everything.
func find(t testing.TB, r *Recall, query string, limit int) Answer {
	t.Helper()
	return asked(t, r, query, stream.Span{}, limit)
}

// said is what was found says, a turn's words or a call's input.
func said(f Found) string {
	if f.Event.HasCall() {
		return f.Event.GetCall().GetInput()
	}
	return strings.Join(f.Event.GetTurn().GetTexts(), "\n")
}

// texts are the words of what was found, sorted.
func texts(a Answer) (got []string) {
	for _, f := range a.Found {
		got = append(got, said(f))
	}
	slices.Sort(got)
	return got
}

// wants checks what a query finds.
func wants(t testing.TB, r *Recall, query string, want ...string) {
	t.Helper()
	got := texts(find(t, r, query, 100))
	if !slices.Equal(got, want) {
		t.Errorf("%s: got %q, want %q", query, got, want)
	}
}
