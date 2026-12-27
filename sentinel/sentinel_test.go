// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sentinel

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/sentinel/sentinelmock"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

//go:generate go tool mockgen -package sentinelmock -destination sentinelmock/marks.go . Marks

// marks are a mock's, holding what is set.
func marks(t *testing.T) (*sentinelmock.MockMarks, map[string]string) {
	t.Helper()
	held := map[string]string{}
	m := sentinelmock.NewMockMarks(gomock.NewController(t))
	m.EXPECT().SetMark(gomock.Any(), gomock.Any(), gomock.Any()).
		AnyTimes().DoAndReturn(
		func(_ context.Context, name, mark string) error {
			held[name] = mark
			return nil
		})
	m.EXPECT().Marked(gomock.Any(), gomock.Any()).AnyTimes().DoAndReturn(
		func(_ context.Context, prefix string) (map[string]string, error) {
			found := map[string]string{}
			for name, mark := range held {
				if strings.HasPrefix(name, prefix) {
					found[name] = mark
				}
			}
			return found, nil
		})
	return m, held
}

// keep puts an account of a claude copy whose units all add up, with what
// change has done to it.
func keep(held map[string]string, copy, version string,
	change func(*stream.Account)) {
	a := stream.Account{Harness: "claude", Version: version, Units: 100,
		Of:    map[string]int64{stream.UnitKept: 100},
		Types: map[string]int64{"user": 100}, Given: 5, Held: 5}
	if change != nil {
		change(&a)
	}
	body, _ := json.Marshal(a)
	held["account:collect:1:"+copy+"/made/up.jsonl"] = string(body)
}

// lost moves some of an account's units to a disposition, with their type.
func lost(of, kind string, n int64) func(*stream.Account) {
	return func(a *stream.Account) {
		a.Of[stream.UnitKept] -= n
		for range n {
			a.Count(of, kind)
		}
	}
}

// look looks, at the end of a whole pass.
func look(t *testing.T, m Marks, known ...string) (Report, []string) {
	t.Helper()
	all := map[string]bool{}
	for _, each := range known {
		all[each] = true
	}
	report, first, err := Look(t.Context(), m, all, true)
	if err != nil {
		t.Fatal(err)
	}
	return report, first
}

// TestSoundAccountsRaiseNothing is quiet over accounts that add up, the
// first time and again, and lists what of them was not kept.
//
//	tests: Look
//	behaviour: raises nothing over sound accounts, and lists what was not kept
//	ft:id=karl.sentinel.sound_accounts_raise_nothing
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestSoundAccountsRaiseNothing(t *testing.T) {
	t.Parallel()
	m, held := marks(t)
	keep(held, "a", "1", nil)
	keep(held, "b", "2", lost(stream.UnitBare, "mode", 50))
	keep(held, "c", "1", lost(stream.UnitLeft, "tool", 5))
	keep(held, "d", "1", lost(stream.UnitMalformed, "", 1))
	// One being written as it was counted is not held to its count.
	keep(held, "e", "1", func(a *stream.Account) {
		a.Units, a.Settling = a.Units+1, true
	})
	losses := []string{"claude bare mode: 50", "claude left tool: 5",
		"claude malformed (untyped): 1"}
	for range 2 {
		report, first := look(t, m)
		if report.Tripped() || len(report.News)+len(first) != 0 ||
			!slices.Equal(report.Losses, losses) {
			t.Errorf("%+v, first %q", report, first)
		}
	}
}

// TestWhatDoesNotAddUpIsAFault names the copy and what is amiss with it.
//
//	tests: Look
//	behaviour: faults an account that does not add up, or cannot be read
//	anti-test of: TestSoundAccountsRaiseNothing
//	ft:id=karl.sentinel.what_does_not_add_up_is_a_fault
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatDoesNotAddUpIsAFault(t *testing.T) {
	t.Parallel()
	m, held := marks(t)
	keep(held, "a", "1", func(a *stream.Account) { a.Units++ })
	held["account:collect:1:b"] = "made up"
	report, _ := look(t, m)
	want := []string{"claude /made/up.jsonl: units not accounted for " +
		"(units 101, given 5, held 5)", "an account cannot be read"}
	if !slices.Equal(report.Faults, want) || !report.Tripped() {
		t.Errorf("%q", report.Faults)
	}
}

// TestWhatIsLostAlarmsUntilKnown alarms an unknown type, lines over the
// cap and a jump in one version's share, each until the config knows it.
//
//	tests: Look
//	behaviour: alarms unknown types, long lines and jumps until known
//	anti-test of: TestSoundAccountsRaiseNothing
//	ft:id=karl.sentinel.what_is_lost_alarms_until_known
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatIsLostAlarmsUntilKnown(t *testing.T) {
	t.Parallel()
	m, held := marks(t)
	keep(held, "a", "1", nil)
	keep(held, "b", "2", lost(stream.UnitUnknown, "made-new", 30))
	keep(held, "c", "1", lost(stream.UnitOverCap, "user", 1))
	report, _ := look(t, m)
	want := []string{"claude: 1 over the line cap user",
		"claude: 30 of unknown type made-new",
		"claude 2: unknown is 30.0% of units, 0.0% in other versions"}
	if !slices.Equal(report.Alarms, want) {
		t.Errorf("%q", report.Alarms)
	}
	report, _ = look(t, m, "claude made-new", "claude over-cap",
		"claude jump:unknown")
	if report.Tripped() || len(report.Losses) != 2 {
		t.Errorf("once known: %+v", report)
	}
}

// TestATypeNeverSeenIsSaidOnceAndListedUntilKnown is new only after the
// first whole pass.
//
//	tests: Look
//	behaviour: says a new type once, and lists it until the config knows it
//	anti-test of: TestSoundAccountsRaiseNothing
//	ft:id=karl.sentinel.a_type_never_seen_is_said_once
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestATypeNeverSeenIsSaidOnceAndListedUntilKnown(t *testing.T) {
	t.Parallel()
	m, held := marks(t)
	keep(held, "a", "1", nil)
	look(t, m)
	keep(held, "b", "2", func(a *stream.Account) {
		a.Types["made-new"] = 1
	})
	report, first := look(t, m)
	want := []string{"claude made-new 2"}
	if !slices.Equal(first, want) || !slices.Equal(report.News, want) ||
		report.Tripped() {
		t.Errorf("first %q, %+v", first, report)
	}
	report, first = look(t, m)
	if len(first) != 0 || !slices.Equal(report.News, want) {
		t.Errorf("again: first %q, news %q", first, report.News)
	}
	if report, _ = look(t, m, "claude made-new"); len(report.News) != 0 {
		t.Errorf("once known: %q", report.News)
	}
}

// TestAStoreThatFailsFailsTheLook gives the failure of each read and write.
//
//	tests: Look
//	behaviour: fails when the store fails, and reports nothing
//	ft:id=karl.sentinel.a_store_that_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAStoreThatFailsFailsTheLook(t *testing.T) {
	t.Parallel()
	down := errors.New("made up")
	for _, at := range []string{"account:", "seen:", "seen.baseline",
		"new:", "set"} {
		sound, held := marks(t)
		keep(held, "a", "1", nil)
		if at == "new:" {
			held["seen.baseline"] = "1"
		}
		m := sentinelmock.NewMockMarks(gomock.NewController(t))
		any := gomock.Any()
		m.EXPECT().Marked(any, any).AnyTimes().DoAndReturn(
			func(ctx context.Context, prefix string) (
				map[string]string, error) {
				if prefix == at {
					return nil, down
				}
				return sound.Marked(ctx, prefix)
			})
		m.EXPECT().SetMark(any, any, any).AnyTimes().DoAndReturn(
			func(ctx context.Context, name, mark string) error {
				if at == "set" {
					return down
				}
				return sound.SetMark(ctx, name, mark)
			})
		if _, _, err := Look(t.Context(), m, nil, true); !errors.Is(err,
			down) {
			t.Errorf("%s: %v", at, err)
		}
	}
}
