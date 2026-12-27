// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"context"
	"iter"
	"testing"

	"github.com/the-vorrh/karl/collect/collectmock"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

// reading is a source to be read on, giving the items of source. It asks
// its index for a line and gives it one, as a read does.
func reading(again bool, failing error, events ...string) stream.Source {
	made := source("a", "1", false, events...)
	items := made.Items
	made.ReadOn = func(ctx context.Context, state []byte,
		index stream.Index) (stream.Reading, error) {
		if failing != nil {
			return stream.Reading{}, failing
		}
		if _, err := index.Find(ctx, []int64{1}); err != nil {
			return stream.Reading{}, err
		}
		reached := func() ([]byte, []stream.Line) {
			return append(state, '+'), []stream.Line{{Ref: 2}}
		}
		return stream.Reading{Again: again, Reached: reached,
			Items: after(ctx, index, items)}, nil
	}
	return made
}

// after gives the index a line and then yields the items.
func after(ctx context.Context, index stream.Index,
	items iter.Seq2[stream.Item, error]) iter.Seq2[stream.Item, error] {
	return func(yield func(stream.Item, error) bool) {
		if err := index.Add(ctx, []stream.Line{{Ref: 3}}); err != nil {
			yield(stream.Item{}, err)
			return
		}
		items(yield)
	}
}

// copyOfA is the name of source a's one copy.
const copyOfA = "collect:1:a"

// TestASourceIsReadOnFromWhereItGotTo hands a source the state held for
// its copy and saves the next with the last items.
//
//	tests: Run
//	behaviour: reads a source on and saves where it got to with its items
//	ft:id=karl.collect.readon.a_source_is_read_on
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestASourceIsReadOnFromWhereItGotTo(t *testing.T) {
	t.Parallel()
	m := mocked(t)
	m.EXPECT().Mark(gomock.Any(), copyOfA)
	m.EXPECT().Reached(gomock.Any(), copyOfA).Return([]byte("s"), nil)
	m.EXPECT().FindLines(gomock.Any(), copyOfA, []int64{1})
	m.EXPECT().AddLines(gomock.Any(), copyOfA, []stream.Line{{Ref: 3}})
	m.EXPECT().PutReached(gomock.Any(), stream.Session{Key: "a"},
		gomock.Len(2), stream.Reach{Copy: copyOfA, State: []byte("s+"),
			Lines: []stream.Line{{Ref: 2}}}).Return(2, nil)
	m.EXPECT().SetMark(gomock.Any(), copyOfA, "1")
	r := ran(t, m, [4]int{1, 0, 1, 0}, reading(false, nil, "x", "y"))
	if r.Added != 2 {
		t.Errorf("added %d", r.Added)
	}
}

// TestASourceReadAgainIsForgottenFirst drops what was indexed before a
// read from the start adds to the index.
//
//	tests: Run
//	behaviour: forgets a copy before reading it from the start
//	anti-test of: TestASourceIsReadOnFromWhereItGotTo
//	ft:id=karl.collect.readon.a_source_read_again_is_forgotten_first
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestASourceReadAgainIsForgottenFirst(t *testing.T) {
	t.Parallel()
	m := mocked(t)
	m.EXPECT().Mark(gomock.Any(), copyOfA)
	m.EXPECT().SetMark(gomock.Any(), copyOfA, "1")
	gomock.InOrder(
		m.EXPECT().Reached(gomock.Any(), copyOfA),
		m.EXPECT().FindLines(gomock.Any(), copyOfA, gomock.Any()),
		m.EXPECT().Forget(gomock.Any(), copyOfA),
		m.EXPECT().AddLines(gomock.Any(), copyOfA, gomock.Any()),
		m.EXPECT().PutReached(gomock.Any(), gomock.Any(), gomock.Any(),
			gomock.Any()),
	)
	ran(t, m, [4]int{1, 0, 1, 0}, reading(true, nil, "x"))
}

// TestAReadOnThatFailsSavesNoState keeps what was read, and leaves the
// state as it was, wherever the failure comes.
//
//	tests: Run
//	behaviour: saves no state from a read that fails
//	anti-test of: TestASourceIsReadOnFromWhereItGotTo
//	ft:id=karl.collect.readon.a_read_on_that_fails_saves_no_state
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAReadOnThatFailsSavesNoState(t *testing.T) {
	t.Parallel()
	for _, where := range []string{"reached", "starting", "forgetting",
		"indexing", "reading", "putting", "saving"} {
		m := mocked(t)
		m.EXPECT().Mark(gomock.Any(), copyOfA)
		m.EXPECT().SetMark(gomock.Any(), probe, "")
		ran(t, m, [4]int{1, 0, 0, 1}, breaksAt(m, where))
	}
}

// failsAt is the error of the call named where, and nil of any other.
func failsAt(where, call string) error {
	if where == call {
		return errMade
	}
	return nil
}

// breaksAt expects the calls of a read on up to one that fails, and gives
// the source to read.
func breaksAt(m *collectmock.MockStore, where string) stream.Source {
	expect, any := m.EXPECT(), gomock.Any()
	expect.Reached(any, any).Return(nil, failsAt(where, "reached"))
	expect.FindLines(any, any, any).MaxTimes(1)
	expect.Forget(any, any).MaxTimes(1).
		Return(failsAt(where, "forgetting"))
	expect.AddLines(any, any, any).MaxTimes(1).
		Return(failsAt(where, "indexing"))
	expect.Put(any, any, any).MaxTimes(1).
		Return(0, failsAt(where, "putting"))
	expect.PutReached(any, any, any, any).MaxTimes(1).
		Return(0, failsAt(where, "saving"))
	return broken(where)
}

// broken is a source that fails to start, or part way, when asked to.
// One that is to fail at a Put holds enough to fill a batch first.
func broken(where string) stream.Source {
	switch where {
	case "starting":
		return reading(false, errMade, "x")
	case "reading":
		return reading(true, nil, "x", "!")
	case "putting":
		return reading(true, nil, numbered(maxItems+1)...)
	}
	return reading(true, nil, "x")
}
