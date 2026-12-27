// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/collect/collectmock"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

//go:generate go tool mockgen -package collectmock -destination collectmock/store.go . Store

// errMade is the made up failure that tests look for.

var errMade = errors.New("made up failure")

// mocked is a store that fails the test on any call not expected of it.
func mocked(t *testing.T) *collectmock.MockStore {
	t.Helper()
	return collectmock.NewMockStore(gomock.NewController(t))
}

// held is the events a session holds in a store, named as source names
// them, in order of name.
func held(t *testing.T, s *store.Store, key string) (got []string) {
	t.Helper()
	for _, text := range turns(t, s, stream.Who{Session: key}) {
		got = append(got, strings.TrimPrefix(text, "words "))
	}
	slices.Sort(got)
	return got
}

// marked is the mark a store has for a session with no origin.
func marked(t *testing.T, s *store.Store, key string) string {
	t.Helper()
	name := markName(source(key, "", false))
	mark, err := s.Mark(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return mark
}

// words is what a turn says.
func words(e *vulturev1.Event) string {
	return strings.Join(e.GetTurn().GetTexts(), "\n")
}

// turn is a turn of one role with these words.
func turn(role vulturev1.Role, text string) *vulturev1.Event {
	return vulturev1.Event_builder{Turn: vulturev1.Turn_builder{
		Role: role.Enum(), Texts: []string{text},
		Kind: vulturev1.TurnKind_TURN_KIND_TYPED.Enum(),
	}.Build()}.Build()
}

// said is an item with a key.
func said(key string) stream.Item {
	user := vulturev1.Role_ROLE_USER
	return stream.Item{Key: key, Event: turn(user, "words "+key)}
}

// source is a session holding the named events. A key of "!" is a failure
// to read at that point.
func source(key, stamp string, whole bool, events ...string) stream.Source {
	items := func(yield func(stream.Item, error) bool) {
		for i, e := range events {
			if e == "!" {
				yield(stream.Item{}, errMade)
				return
			}
			item := said(e)
			item.Position = int64(i + 1)
			if !yield(item, nil) {
				return
			}
		}
	}
	return stream.Source{
		Session: stream.Session{Key: key}, Stamp: stamp,
		Whole: whole, Items: items,
	}
}

// each yields the sources.
func each(sources ...stream.Source) iter.Seq2[stream.Source, error] {
	return func(yield func(stream.Source, error) bool) {
		for _, s := range sources {
			if !yield(s, nil) {
				return
			}
		}
	}
}

// ran runs and checks the counts, which are seen, unchanged, stored and
// failed, and that the failures match them.
func ran(
	t *testing.T, m Store, want [4]int, sources ...stream.Source,
) Report {
	t.Helper()
	r, err := Run(context.Background(), m, each(sources...))
	got := [4]int{r.Seen, r.Unchanged, r.Stored, r.Failed}
	if err != nil || got != want || len(r.Failures) != r.Failed {
		t.Fatalf("got %+v, error %v", r, err)
	}
	for _, f := range r.Failures {
		if !errors.Is(f.Err, errMade) {
			t.Fatalf("failure %v", f.Err)
		}
	}
	return r
}

// TestStamps checks that only a source with a new or empty stamp is read.
//
//	tests: Run
//	behaviour: leaves a source with an unchanged stamp unread
//	ft:id=karl.collect.collect.stamps
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestStamps(t *testing.T) {
	t.Parallel()
	s := database(t)
	a, b := source("a", "1", false, "x"), source("b", "", true, "y")
	first := ran(t, s, [4]int{2, 0, 2, 0}, a, b)
	if first.Added != 2 || first.Replaced != 1 || marked(t, s, "a") != "1" {
		t.Fatalf("got %+v", first)
	}
	a.Items = func(func(stream.Item, error) bool) { t.Error("a was read") }
	ran(t, s, [4]int{2, 1, 1, 0}, a, b)
	if marked(t, s, "b") != "" {
		t.Fatal("an empty stamp was marked")
	}
}

// TestWholeUnreadable checks that a whole source with an error is not
// replaced, and that the next source goes on.
//
//	tests: Run
//	behaviour: does not replace a whole source that cannot be read
//	anti-test of: TestStamps
//	ft:id=karl.collect.collect.whole_unreadable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-22
func TestWholeUnreadable(t *testing.T) {
	t.Parallel()
	s := database(t)
	ran(t, s, [4]int{1, 0, 1, 0}, source("a", "1", true, "x", "y"))
	r := ran(t, s, [4]int{2, 0, 1, 1},
		source("a", "2", true, "z", "!"), source("b", "1", true, "w"))
	if !slices.Equal(held(t, s, "a"), []string{"x", "y"}) ||
		marked(t, s, "a") != "1" || r.Failures[0].Session.Key != "a" {
		t.Fatalf("held %v", held(t, s, "a"))
	}
}

// TestGrowingUnreadable checks that what came before an error is kept, and
// that the source is not marked.
//
//	tests: Run
//	behaviour: keeps what came before a read error, without a mark
//	ft:id=karl.collect.collect.growing_unreadable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestStamps
//	added: 2026-12-22
func TestGrowingUnreadable(t *testing.T) {
	t.Parallel()
	s := database(t)
	r := ran(t, s, [4]int{2, 0, 1, 1},
		source("a", "1", false, "x", "y", "!", "z"),
		source("b", "1", false, "w"))
	if !slices.Equal(held(t, s, "a"), []string{"x", "y"}) || r.Added != 3 ||
		marked(t, s, "a") != "" {
		t.Fatalf("held %v, got %+v", held(t, s, "a"), r)
	}
}

// TestErrorForSource checks an error that comes in place of a source.
//
//	tests: Run
//	behaviour: counts an error given in place of a source and goes on
//	ft:id=karl.collect.collect.error_for_source
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestErrorForSource(t *testing.T) {
	t.Parallel()
	sources := func(yield func(stream.Source, error) bool) {
		_ = yield(stream.Source{}, errMade) &&
			yield(source("a", "1", false, "x"), nil)
	}
	r, err := Run(context.Background(), database(t), sources)
	if err != nil || r.Seen != 2 || r.Failed != 1 || r.Stored != 1 ||
		!errors.Is(r.Failures[0].Err, errMade) {
		t.Fatalf("got %+v, error %v", r, err)
	}
}

// takes expects one replace of a session, of so many items.
func takes(
	t *testing.T, m *collectmock.MockStore, session any, items int,
) {
	m.EXPECT().ReplaceFrom(gomock.Any(), session, gomock.Any()).DoAndReturn(
		func(_ context.Context, _ stream.Session,
			from iter.Seq2[stream.Item, error]) (int, error) {
			n := 0
			for range from {
				n++
			}
			if n != items {
				t.Errorf("replaced with %d items, want %d", n, items)
			}
			return 0, nil
		})
}

// refusing is a store that takes marks, and refuses every write to the
// session of one key.
func refusing(t *testing.T, key string) Store {
	m := mocked(t)
	refused := func(s stream.Session) error {
		if s.Key == key {
			return errMade
		}
		return nil
	}
	m.EXPECT().Mark(gomock.Any(), gomock.Any()).AnyTimes()
	m.EXPECT().SetMark(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	m.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(_ context.Context, s stream.Session,
			_ []stream.Item) (int, error) {
			return 0, refused(s)
		})
	m.EXPECT().ReplaceFrom(gomock.Any(), gomock.Any(), gomock.Any()).
		AnyTimes().DoAndReturn(func(_ context.Context, s stream.Session,
		_ iter.Seq2[stream.Item, error]) (int, error) {
		return 0, refused(s)
	})
	return m
}

// TestOneSessionRefused checks that a failure the store recovers from does
// not stop the run.
//
//	tests: Run
//	behaviour: goes on past a session the store refuses
//	ft:id=karl.collect.collect.one_session_refused
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestOneSessionRefused(t *testing.T) {
	t.Parallel()
	ran(t, refusing(t, "a"), [4]int{3, 0, 1, 2},
		source("a", "1", false, "x"), source("a", "1", true, "x"),
		source("b", "1", true, "y"))
}

// TestStoreDead checks that a store that takes no writes stops the run.
//
//	tests: Run
//	behaviour: stops at once when the store takes no writes
//	anti-test of: TestOneSessionRefused
//	ft:id=karl.collect.collect.store_dead
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestStoreDead(t *testing.T) {
	t.Parallel()
	m := mocked(t)
	m.EXPECT().Mark(gomock.Any(), "collect:1:a").Return("", errMade)
	m.EXPECT().SetMark(gomock.Any(), probe, "").Return(errMade)
	r, err := Run(context.Background(), m,
		each(source("a", "1", false, "x"), source("b", "1", false, "y")))
	if !errors.Is(err, errMade) || r.Seen != 1 || r.Failed != 1 {
		t.Fatalf("got %+v, error %v", r, err)
	}
}

// numbered makes so many event keys, in order.
func numbered(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("%06d", i)
	}
	return keys
}

// past is just past one batch, where a run is cancelled with one batch
// stored and another begun, and more is a few events further.
const (
	past = maxItems + 5
	more = maxItems + 10
)

// cancelling is a growing source that cancels after so many events.

func cancelling(cancel func(), after, of int) stream.Source {
	s := source("big", "1", false, numbered(of)...)
	items := s.Items
	s.Items = func(yield func(stream.Item, error) bool) {
		n := 0
		for item, err := range items {
			if n++; n > after {
				cancel()
			}
			if !yield(item, err) {
				return
			}
		}
	}
	return s
}

// counting is a source that counts the items asked of it.
func counting(n *int, s stream.Source) stream.Source {
	items := s.Items
	s.Items = func(yield func(stream.Item, error) bool) {
		for item, err := range items {
			*n++
			if !yield(item, err) {
				return
			}
		}
	}
	return s
}

// TestInterrupted checks the counts of a cancelled run, that it stops
// reading, and that the next run finishes the work.

// tests: Run
// behaviour: counts a cancelled run rightly and finishes it next time
// ft:id=karl.collect.collect.interrupted
// ft:role=correctness
// ft:inputs=inline
// ft:constraints=deterministic;postgres
// ft:objective=none
// added: 2026-12-22
func TestInterrupted(t *testing.T) {
	t.Parallel()
	s := database(t)
	ctx, cancel := context.WithCancel(context.Background())
	read := 0
	big := counting(&read, cancelling(cancel, past, more))
	r, err := Run(ctx, s, each(source("a", "1", false, "x"),
		big, source("c", "1", false, "y")))
	got := [4]int{r.Seen, r.Unchanged, r.Stored, r.Failed}
	if !errors.Is(err, context.Canceled) || got != [4]int{2, 0, 1, 1} ||
		r.Added != 1+maxItems || marked(t, s, "big") != "" {
		t.Fatalf("got %+v, error %v", r, err)
	}
	if read != past+1 {
		t.Errorf("read %d items, %d past the cancel", read, read-past)
	}
	next := ran(t, s, [4]int{3, 1, 2, 0}, source("a", "1", false, "x"),
		source("big", "1", false, numbered(more)...),
		source("c", "1", false, "y"))
	if next.Added != more-maxItems+1 || marked(t, s, "big") != "1" {
		t.Fatalf("got %+v", next)
	}
}

// TestCancelledBefore checks that nothing is asked of the store once the
// run is cancelled.
//
//	tests: Run
//	behaviour: asks nothing of the store once cancelled
//	anti-test of: TestInterrupted
//	ft:id=karl.collect.collect.cancelled_before
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestCancelledBefore(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := Run(ctx, mocked(t), each(source("a", "1", false, "x")))
	if !errors.Is(err, context.Canceled) || r.Seen != 0 {
		t.Fatalf("got %+v, error %v", r, err)
	}
}

// TestEmptySessions checks that a session with no items is still recorded.
//
//	tests: Run
//	behaviour: records a session that has no items
//	ft:id=karl.collect.collect.empty_sessions
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=TestCancelledBefore
//	added: 2026-12-22
func TestEmptySessions(t *testing.T) {
	t.Parallel()
	m := mocked(t)
	m.EXPECT().Mark(gomock.Any(), gomock.Any()).AnyTimes()
	m.EXPECT().SetMark(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	growing, whole := source("a", "1", false), source("b", "1", true)
	m.EXPECT().Put(gomock.Any(), growing.Session, gomock.Len(0))
	takes(t, m, whole.Session, 0)
	ran(t, m, [4]int{2, 0, 2, 0}, growing, whole)
}

// meter keeps what is measured at each Put of a store that keeps nothing.
type meter struct {
	peak, largest, events int
}

// put counts what it is given and looks at what is still held.
func (m *meter) put(
	_ context.Context, _ stream.Session, items []stream.Item,
) (int, error) {
	total := 0
	for _, i := range items {
		total += size(i)
	}
	if len(items) > 1 {
		m.largest = max(m.largest, total)
	}
	m.events += len(items)
	var stats runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&stats)
	m.peak = max(m.peak, int(stats.HeapAlloc))
	return len(items), nil
}

// generated is a growing session made as it is read, so that only what
// collect holds on to stays in memory.
func generated(sizes iter.Seq[int]) stream.Source {
	s := source("huge", "1", false)
	s.Items = func(yield func(stream.Item, error) bool) {
		n := 0
		for size := range sizes {
			n++
			item := said(fmt.Sprint(n))
			text := strings.Repeat("a", size)
			item.Event = turn(vulturev1.Role_ROLE_USER, text)
			if !yield(item, nil) {
				return
			}
		}
	}
	return s
}

// uneven is the sizes of many events, mostly small, with some larger than a
// batch.
func uneven(yield func(int) bool) {
	for i := range 5000 {
		size := 1 << 10
		if i%10 == 0 {
			size = 1 << 20
		}
		if i%1000 == 999 {
			size = maxBytes + 1
		}
		if !yield(size) {
			return
		}
	}
}

// TestHugeSource streams hundreds of megabytes, with events larger than a
// batch among them, and checks the heap stays far below that.
//
//	tests: Run
//	behaviour: bounds each batch and the heap for a very large session
//	ft:id=karl.collect.collect.huge_source
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestHugeSource(t *testing.T) {
	m, seen := mocked(t), &meter{}
	m.EXPECT().Mark(gomock.Any(), gomock.Any())
	m.EXPECT().SetMark(gomock.Any(), gomock.Any(), gomock.Any())
	m.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(seen.put)
	ran(t, m, [4]int{1, 0, 1, 0}, generated(uneven))
	if seen.events != 5000 || seen.largest > maxBytes || seen.peak > 48<<20 {
		t.Fatalf("got %+v", *seen)
	}
}

// TestAWholeSourceGoesInOneCall is not batched, however long it is, since
// each batch would replace the one before.
//
//	tests: Run
//	behaviour: replaces a long whole source in one call
//	anti-test of: TestHugeSource
//	ft:id=karl.collect.collect.whole_source_goes_in_one_call
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-22
func TestAWholeSourceGoesInOneCall(t *testing.T) {
	t.Parallel()
	m := mocked(t)
	m.EXPECT().Mark(gomock.Any(), gomock.Any()).AnyTimes()
	m.EXPECT().SetMark(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	takes(t, m, gomock.Any(), more)
	ran(t, m, [4]int{1, 0, 1, 0},
		source("a", "1", true, numbered(more)...))
}

// TestWholeMarkUnreadable leaves a whole source alone when it cannot be
// told whether there are other copies.
//
//	tests: Run
//	behaviour: replaces nothing when the copy mark cannot be read
//	ft:id=karl.collect.collect.whole_mark_unreadable
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestWholeMarkUnreadable(t *testing.T) {
	t.Parallel()
	m := mocked(t)
	m.EXPECT().Mark(gomock.Any(), "collect:1:a")
	m.EXPECT().Mark(gomock.Any(), "collect.whole:a").Return("", errMade)
	m.EXPECT().SetMark(gomock.Any(), probe, "")
	ran(t, m, [4]int{1, 0, 0, 1}, source("a", "1", true, "x"))
}

// TestAFailedBatchStopsTheSource reads no further once a batch is refused,
// and leaves it unmarked.
//
//	tests: Run
//	behaviour: puts nothing after a batch the store refuses
//	ft:id=karl.collect.collect.failed_batch_stops_source
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-22
func TestAFailedBatchStopsTheSource(t *testing.T) {
	t.Parallel()
	m := mocked(t)
	m.EXPECT().Mark(gomock.Any(), gomock.Any())
	m.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any()).
		Return(0, errMade)
	m.EXPECT().SetMark(gomock.Any(), probe, "")
	ran(t, m, [4]int{1, 0, 0, 1},
		source("a", "1", false, numbered(maxItems+more)...))
}

// TestAReplacementGivenUpReadsNoFurther has the store stop at the first
// item of a whole source, as it does when a write fails.
//
//	tests: Run
//	behaviour: reads a whole source no further than the store takes it
//	anti-test of: TestAWholeSourceGoesInOneCall
//	ft:id=karl.collect.collect.a_replacement_given_up
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAReplacementGivenUpReadsNoFurther(t *testing.T) {
	t.Parallel()
	m := mocked(t)
	m.EXPECT().Mark(gomock.Any(), gomock.Any()).AnyTimes()
	m.EXPECT().SetMark(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	m.EXPECT().ReplaceFrom(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, _ stream.Session,
			items iter.Seq2[stream.Item, error]) (int, error) {
			for range items {
				break
			}
			return 0, errMade
		})
	ran(t, m, [4]int{1, 0, 0, 1}, source("a", "1", true, "x", "y"))
}
