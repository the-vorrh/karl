// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package export_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/export"
	"github.com/the-vorrh/karl/export/exportmock"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"go.uber.org/mock/gomock"
)

// family are sessions: ada's, its subagent and that one's, bo's, and a
// subagent of a session not held.
var family = []store.Standing{
	{ID: 1, Key: "claude:a", Native: "a", Platform: "claude", Called: "ada"},
	{ID: 3, Key: "claude:deep", Native: "deep", Platform: "claude",
		Parent: "sub", Called: "ada"},
	{ID: 2, Key: "claude:sub", Native: "sub", Platform: "claude",
		Parent: "a"},
	{ID: 4, Key: "claude:b", Native: "b", Platform: "claude", Called: "bo"},
	{ID: 5, Key: "codex:x", Native: "x", Platform: "codex", Parent: "a"},
}

// identify is the family's sessions with a key or a platform id.
func identify(_ context.Context, asked string) ([]store.Identity, error) {
	var got []store.Identity
	for _, st := range family {
		if asked == st.Key || asked == st.Native {
			got = append(got, store.Identity{Key: st.Key,
				Platform: st.Platform, Native: st.Native})
		}
	}
	return got, nil
}

// picked are the keys a pick reads, in order.
func picked(t *testing.T, pick export.Pick) ([]string, error) {
	s := exportmock.NewMockStore(gomock.NewController(t))
	some := gomock.Any()
	s.EXPECT().Standing(some).Return(family, nil)
	s.EXPECT().Identify(some, some).AnyTimes().DoAndReturn(identify)
	var read []string
	s.EXPECT().Span(some, some, some).AnyTimes().DoAndReturn(
		func(_ context.Context, span stream.Span, limit int) (
			[]store.Stored, error) {
			key := span.Who[0].Session
			if limit == 1 {
				// Only a and b said anything in the time asked.
				if key == "claude:a" || key == "claude:b" {
					return []store.Stored{{}}, nil
				}
				return nil, nil
			}
			read = append(read, key)
			return nil, nil
		})
	_, err := export.Write(t.Context(), io.Discard, s, pick, nil)
	return read, err
}

// TestSessionsArePicked picks by name, id, time and subagents.
//
//	tests: Pick, Write
//	behaviour: writes the sessions asked for, and subagents only when asked
//	ft:id=karl.export.pick.sessions
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestSessionsArePicked(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		pick export.Pick
		want []string
	}{
		"all": {export.Pick{}, []string{"claude:a", "claude:b"}},
		"subs": {export.Pick{Subs: true}, []string{"claude:a", "claude:b",
			"claude:deep", "claude:sub", "codex:x"}},
		"name": {export.Pick{Names: []string{"ada"}},
			[]string{"claude:a"}},
		"name and subs": {export.Pick{Names: []string{"ada"}, Subs: true},
			[]string{"claude:a", "claude:deep", "claude:sub"}},
		"a key as of": {export.Pick{Names: []string{"claude:b"}},
			[]string{"claude:b"}},
		"a subagent by id": {export.Pick{Sessions: []string{"sub"}},
			[]string{"claude:sub"}},
		"by key": {export.Pick{Sessions: []string{"claude:b", "x"}},
			[]string{"claude:b", "codex:x"}},
		"in a time": {export.Pick{From: base, Subs: true},
			[]string{"claude:a", "claude:b"}},
		"a name and an id": {export.Pick{Names: []string{"ada"},
			Sessions: []string{"b"}},
			[]string{"claude:a", "claude:b"}},
	} {
		got, err := picked(t, c.pick)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// TestASlipWritesNothing asks for what karl does not have.
//
//	tests: Pick
//	behaviour: refuses a name or id that no session has
//	anti-test of: TestSessionsArePicked
//	ft:id=karl.export.pick.unknown
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestASlipWritesNothing(t *testing.T) {
	t.Parallel()
	got, err := picked(t, export.Pick{Names: []string{"ada", "cy"},
		Sessions: []string{"zz"}})
	if err == nil || err.Error() != "karl has no session cy, zz" ||
		len(got) != 0 {
		t.Errorf("got %q, %v", got, err)
	}
	got, err = picked(t, export.Pick{Names: []string{"cy"}})
	if err == nil || len(got) != 0 {
		t.Errorf("one unknown name: %q, %v", got, err)
	}
}

// errMade is a made failure.
var errMade = errors.New("made up failure")

// failing is a mock store whose reads fail, the sessions' or the events'.
func failing(t *testing.T, standing, span error) *exportmock.MockStore {
	s := exportmock.NewMockStore(gomock.NewController(t))
	some := gomock.Any()
	s.EXPECT().Standing(some).Return(family[:1], standing)
	s.EXPECT().Span(some, some, some).AnyTimes().Return(
		[]store.Stored{event(1, typed("x"))}, span)
	return s
}

// TestAStoreThatFailsIsReported fails each read, and a write.
//
//	tests: Write
//	behaviour: reports a read or a write that fails
//	ft:id=karl.export.write.failures
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestAStoreThatFailsIsReported(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		s    *exportmock.MockStore
		pick export.Pick
		out  io.Writer
	}{
		{failing(t, errMade, nil), export.Pick{}, io.Discard},
		{failing(t, nil, errMade), export.Pick{}, io.Discard},
		{failing(t, nil, errMade), export.Pick{From: base}, io.Discard},
		{failing(t, nil, nil), export.Pick{}, broken{}},
		// Too long to be held until the end, so it fails part way.
		{holding(t, event(1, typed(strings.Repeat("x", 1<<16)))),
			export.Pick{}, broken{}},
	} {
		_, err := export.Write(t.Context(), c.out, c.s, c.pick, nil)
		if !errors.Is(err, errMade) {
			t.Errorf("got %v", err)
		}
	}
}

// broken is a writer that takes nothing.
type broken struct{}

// Write fails.
func (broken) Write([]byte) (int, error) { return 0, errMade }

// TestDamageIsCounted reads a session with events karl cannot read, in a
// time asked for, and one with nothing left to write.
//
//	tests: Write
//	behaviour: writes what can be read of damaged sessions and counts it
//	ft:id=karl.export.write.damage
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestDamageIsCounted(t *testing.T) {
	t.Parallel()
	lost := &store.Damage{IDs: []int64{7, 8}}
	for events, want := range map[int]string{
		1: "events karl cannot read: 2",
		0: "sessions with nothing to write: 1",
	} {
		s := exportmock.NewMockStore(gomock.NewController(t))
		some := gomock.Any()
		s.EXPECT().Standing(some).Return(family[:1], nil)
		got := []store.Stored{event(1, typed("x"))}[:events]
		s.EXPECT().Span(some, some, some).AnyTimes().Return(got, lost)
		paced := 0
		var out strings.Builder
		counts, err := export.Write(t.Context(), &out, s,
			export.Pick{From: base}, func() { paced++ })
		if err != nil || paced != 1 || counts.Conversations != events ||
			!strings.Contains(counts.String(), want) {
			t.Errorf("%d events: %v, %s", events, err, counts)
		}
	}
}

// TestAnIDOfSeveralSessionsWritesNothing asks by an id two sessions have,
// and by one the store cannot look up.
//
//	tests: Pick, identified
//	behaviour: refuses an id that fits several sessions, naming them
//	anti-test of: TestSessionsArePicked
//	ft:id=karl.export.pick.an_id_of_several
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestAnIDOfSeveralSessionsWritesNothing(t *testing.T) {
	t.Parallel()
	two := []store.Identity{
		{Key: "claude:a", Platform: "claude", Native: "made-up-1"},
		{Key: "claude:b", Platform: "claude", Native: "made-up-2"}}
	for says, fail := range map[string]error{
		`several sessions are "made-up", so ask for one: ` +
			`claude:made-up-1, claude:made-up-2`: nil,
		errMade.Error(): errMade,
	} {
		s := exportmock.NewMockStore(gomock.NewController(t))
		s.EXPECT().Standing(gomock.Any()).Return(family, nil)
		s.EXPECT().Identify(gomock.Any(), "made-up").Return(two, fail)
		var out strings.Builder
		_, err := export.Write(t.Context(), &out, s,
			export.Pick{Sessions: []string{"made-up"}}, nil)
		if err == nil || err.Error() != says || out.Len() != 0 {
			t.Errorf("wrote %q, %v", out.String(), err)
		}
	}
}
