// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// counted is a source of three units that keeps an account of them.
func counted() stream.Source {
	of := source("a", "1", false, "x", "y", "z")
	of.Session.Platform = "claude"
	of.Account = func() stream.Account {
		return stream.Account{Units: 3,
			Of: map[string]int64{stream.UnitKept: 3}}
	}
	return of
}

// long is a growing source of five units so large that two batches of two
// are put before its last.
func long() stream.Source {
	const n = 5
	of := counted()
	of.Items = func(yield func(stream.Item, error) bool) {
		words := strings.Repeat("a", maxBytes*2/5)
		for i := range n {
			item := said(fmt.Sprintf("k%d", i))
			item.Event = turn(vulturev1.Role_ROLE_USER, words)
			item.Position = int64(i + 1)
			if !yield(item, nil) {
				return
			}
		}
	}
	of.Account = func() stream.Account {
		return stream.Account{Units: n,
			Of: map[string]int64{stream.UnitKept: n}}
	}
	return of
}

// first applies a change to the first batch only.
func first(change func([]stream.Item) []stream.Item,
) func([]stream.Item) []stream.Item {
	done := false
	return func(items []stream.Item) []stream.Item {
		if done {
			return items
		}
		done = true
		return change(items)
	}
}

// replacingWith is the store's ReplaceFrom, with change at the items.
func replacingWith(to *store.Store,
	change func([]stream.Item) []stream.Item) func(context.Context,
	stream.Session, iter.Seq2[stream.Item, error]) (int, error) {
	return func(ctx context.Context, s stream.Session,
		from iter.Seq2[stream.Item, error]) (int, error) {
		var all []stream.Item
		for item, err := range from {
			if err != nil {
				return 0, err
			}
			all = append(all, item)
		}
		return to.ReplaceFrom(ctx, s, func(
			yield func(stream.Item, error) bool) {
			for _, item := range change(all) {
				if !yield(item, nil) {
					return
				}
			}
		})
	}
}

// accounted collects a source into a real store through a mock that has
// change at the items on their way, and returns its account.
func accounted(t *testing.T, of stream.Source,
	change func([]stream.Item) []stream.Item) stream.Account {
	t.Helper()
	to := opened(t)
	t.Cleanup(to.Close)
	m, any := mocked(t), gomock.Any()
	m.EXPECT().Mark(any, any).AnyTimes().DoAndReturn(to.Mark)
	m.EXPECT().SetMark(any, any, any).AnyTimes().DoAndReturn(to.SetMark)
	m.EXPECT().Put(any, any, any).AnyTimes().DoAndReturn(
		func(ctx context.Context, s stream.Session,
			items []stream.Item) (int, error) {
			return to.Put(ctx, s, change(items))
		})
	m.EXPECT().PutReached(any, any, any, any).MaxTimes(1).DoAndReturn(
		func(ctx context.Context, s stream.Session, items []stream.Item,
			reach stream.Reach) (int, error) {
			return to.PutReached(ctx, s, change(items), reach)
		})
	m.EXPECT().Held(any, any, any).AnyTimes().DoAndReturn(to.Held)
	m.EXPECT().ReplaceFrom(any, any, any).MaxTimes(1).DoAndReturn(
		replacingWith(to, change))
	ran(t, m, [4]int{1, 0, 1, 0}, of)
	mark, err := to.Mark(t.Context(), accountName(of))
	var got stream.Account
	if err == nil {
		err = json.Unmarshal([]byte(mark), &got)
	}
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// whole is the counted source, to be replaced whole or not.
func whole(replaced bool) stream.Source {
	of := counted()
	of.Whole = replaced
	return of
}

// TestAnAccountSaysWhatWasGivenIsHeld keeps a source's account beside it,
// with every event counted and nothing amiss, over one batch or several.
//
//	tests: Run
//	behaviour: keeps an account saying every event given is held
//	ft:id=karl.collect.account.what_was_given_is_held
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestAnAccountSaysWhatWasGivenIsHeld(t *testing.T) {
	t.Parallel()
	same := func(items []stream.Item) []stream.Item { return items }
	for _, of := range []stream.Source{whole(false), whole(true), long()} {
		got := accounted(t, of, same)
		n := of.Account().Units
		if got.Given != n || got.Held != n || got.Added != n ||
			got.Harness != "claude" || len(got.Faults()) != 0 {
			t.Errorf("whole %v: %+v: %v", of.Whole, got, got.Faults())
		}
	}
}

// TestAnEventLostOrDoubledOnTheWayIsAFault drops one item before it
// reaches the store, and then stores one twice: in a source of one batch,
// and in the first of several.
//
//	tests: Run
//	behaviour: faults an event given and not held, or stored over again
//	anti-test of: TestAnAccountSaysWhatWasGivenIsHeld
//	ft:id=karl.collect.account.an_event_lost_or_doubled_is_a_fault
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestAnEventLostOrDoubledOnTheWayIsAFault(t *testing.T) {
	t.Parallel()
	for want, change := range map[string]func(
		[]stream.Item) []stream.Item{
		"events given and not held": func(
			items []stream.Item) []stream.Item {
			return items[1:]
		},
		"more events stored than given": func(
			items []stream.Item) []stream.Item {
			twice := items[0]
			twice.Key = "made-up-again"
			return append(slices.Clip(items), twice)
		},
	} {
		of := []stream.Source{whole(false), whole(true), long()}
		for _, of := range of {
			got := accounted(t, of, first(change))
			if faults := got.Faults(); !slices.Equal(faults,
				[]string{want}) {
				t.Errorf("%s, whole %v: %v of %+v", want, of.Whole,
					faults, got)
			}
		}
	}
}

// part is one read of a source that is read on: its stamp, whether it
// started again, what it gave and what it counted.
func part(stamp string, again bool, counted stream.Account,
	events ...string) stream.Source {
	of := reading(again, nil, events...)
	of.Stamp, of.Session.Platform = stamp, "claude"
	read := of.ReadOn
	of.ReadOn = func(ctx context.Context, state []byte,
		index stream.Index) (stream.Reading, error) {
		made, err := read(ctx, state, index)
		made.Account = func() stream.Account { return counted }
		return made, err
	}
	return of
}

// allKept is an account of so many units, all kept.
func allKept(n int64) stream.Account {
	return stream.Account{Units: n,
		Of: map[string]int64{stream.UnitKept: n}}
}

// TestAnAccountIsSummedOverTheReadsThatGoOn reads a source, reads on from
// there, and then reads it from the start again.
//
//	tests: Run
//	behaviour: sums the account over reads that go on, and begins it again
//	ft:id=karl.collect.account.summed_over_reads_that_go_on
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=TestAnEventLostOrDoubledOnTheWayIsAFault
//	added: 2026-12-23
func TestAnAccountIsSummedOverTheReadsThatGoOn(t *testing.T) {
	t.Parallel()
	to := opened(t)
	t.Cleanup(to.Close)
	after := func(of stream.Source) (got stream.Account) {
		ran(t, to, [4]int{1, 0, 1, 0}, of)
		mark, err := to.Mark(t.Context(), accountName(of))
		if err == nil {
			err = json.Unmarshal([]byte(mark), &got)
		}
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	early := allKept(2)
	early.Version, early.Settling = "1.0", true
	after(part("1", true, early, "x", "y"))
	got := after(part("2", false, allKept(1), "z"))
	if got.Units != 3 || got.Of[stream.UnitKept] != 3 || got.Given != 3 ||
		got.Held != 3 || got.Added != 3 || got.Version != "1.0" ||
		got.Settling {
		t.Errorf("after two parts: %+v", got)
	}
	got = after(part("3", true, allKept(3), "x", "y", "z"))
	if got.Units != 3 || got.Given != 3 || got.Held != 3 || got.Added != 0 ||
		got.Version != "" {
		t.Errorf("after starting again: %+v", got)
	}
}
