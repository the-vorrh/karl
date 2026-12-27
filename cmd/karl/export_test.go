// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/the-vorrh/karl/export"
	"github.com/the-vorrh/karl/export/exportmock"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"github.com/the-vorrh/puzzlemouth/pzmtest"
	vulturev1 "github.com/the-vorrh/vulture/api/vulture/v1"
	"go.uber.org/mock/gomock"
)

// withSessions is a mock store of so many sessions, each of so many turns.
func withSessions(ctl *gomock.Controller, sessions, turns int,
) *exportmock.MockStore {
	s := exportmock.NewMockStore(ctl)
	var standing []store.Standing
	for i := range sessions {
		standing = append(standing, store.Standing{ID: int64(i),
			Key: fmt.Sprintf("claude:%d", i)})
	}
	var events []store.Stored
	role := vulturev1.Role_ROLE_USER
	for i := range turns {
		turn := vulturev1.Turn_builder{Role: &role,
			Texts: []string{strings.Repeat("made up words ", 20)}}
		events = append(events, store.Stored{
			Ref: fmt.Sprintf("%032x", i), Time: time.Unix(1, 0),
			Event: vulturev1.Event_builder{Turn: turn.Build()}.Build()})
	}
	some := gomock.Any()
	s.EXPECT().Standing(some).AnyTimes().Return(standing, nil)
	s.EXPECT().Identify(some, some).AnyTimes()
	s.EXPECT().Span(some, some, some).AnyTimes().DoAndReturn(
		func(context.Context, stream.Span, int) ([]store.Stored, error) {
			return events, nil
		})
	return s
}

// opening builds a world whose store is a mock of one session, or fails to
// open, and checks the url it is opened at.
func opening(t *testing.T, errs *strings.Builder, fail error,
) func(*gomock.Controller) *pzm.Tool {
	return func(ctl *gomock.Controller) *pzm.Tool {
		w := newWorld(defaults(), dial)
		w.errs = errs
		w.open = func(_ context.Context, url string) (
			export.Store, func(), error) {
			if url != "postgres:///made" {
				t.Errorf("opened %q", url)
			}
			return withSessions(ctl, 1, 2), func() {}, fail
		}
		return w.tool()
	}
}

// exporting is a fixture of export with a database set.
func exporting(args ...string) pzmtest.Fixture {
	return pzmtest.NewFixture(append([]string{"export"}, args...)...).
		WithConfig(fstest.MapFS{"karl/config": {
			Data: []byte("database postgres:///made\n")}})
}

// conversations counts those in an export's text.
func conversations(t *testing.T, text string) int {
	t.Helper()
	var all []map[string]any
	if err := json.Unmarshal([]byte(text), &all); err != nil {
		t.Fatal(err, text)
	}
	return len(all)
}

// TestExportWritesWhereItIsTold writes to standard output, to a new file,
// and nowhere for a dry run.
//
//	tests: verbs.export, target, verbs.tally
//	behaviour: writes the export out or to a new file, the counts apart
//	ft:id=karl.cmd.export.targets
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestExportWritesWhereItIsTold(t *testing.T) {
	t.Parallel()
	var errs strings.Builder
	got := pzmtest.Run(t, opening(t, &errs, nil), exporting())
	if got.Code() != 0 || conversations(t, got.Output()) != 1 ||
		!strings.HasPrefix(errs.String(), "1 conversations, 2 messages") {
		t.Fatalf("%d %q %q", got.Code(), got.Errors(), errs.String())
	}
	into := filepath.Join(t.TempDir(), "conversations.json")
	got = pzmtest.Run(t, opening(t, &errs, nil),
		exporting("--into", into, "--all", "--share", "2"))
	text, err := os.ReadFile(into)
	if got.Code() != 0 || err != nil || conversations(t, string(text)) != 1 ||
		!strings.HasPrefix(got.Output(), "1 conversations") {
		t.Fatalf("%d %q %v", got.Code(), got.Output(), err)
	}
	dry := into + ".dry"
	got = pzmtest.Run(t, opening(t, &errs, nil),
		exporting("--into", dry, "--dry-run"))
	if _, err := os.Stat(dry); got.Code() != 0 || !os.IsNotExist(err) ||
		!strings.HasPrefix(got.Output(), "would write 1 conversations") {
		t.Errorf("dry run: %d %q %v", got.Code(), got.Output(), err)
	}
}

// TestExportNeverWritesOver names a file already there, and leaves no half
// of one behind.
//
//	tests: target
//	behaviour: refuses a file that is there, and removes a failed one
//	anti-test of: TestExportWritesWhereItIsTold
//	ft:id=karl.cmd.export.never_over
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestExportNeverWritesOver(t *testing.T) {
	t.Parallel()
	var errs strings.Builder
	there := filepath.Join(t.TempDir(), "mine")
	if err := os.WriteFile(there, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := pzmtest.Run(t, opening(t, &errs, nil),
		exporting("--into", there))
	text, err := os.ReadFile(there)
	if got.Code() != 1 || err != nil || string(text) != "mine" {
		t.Errorf("%d %q, %q", got.Code(), got.Errors(), text)
	}
	half := there + ".new"
	got = pzmtest.Run(t, opening(t, &errs, nil),
		exporting("--into", half, "--session", "nobody"))
	if _, err := os.Stat(half); got.Code() != 1 || !os.IsNotExist(err) {
		t.Errorf("%d %q left %v", got.Code(), got.Errors(), err)
	}
}

// TestExportSaysWhatItCannotDo lacks a database, a date or a store.
//
//	tests: verbs.export, moment, picked
//	behaviour: says why an export cannot be made
//	ft:id=karl.cmd.export.refusals
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestExportSaysWhatItCannotDo(t *testing.T) {
	t.Parallel()
	var errs strings.Builder
	got := pzmtest.Run(t, opening(t, &errs, nil),
		pzmtest.NewFixture("export"))
	if got.Code() != 1 || !strings.Contains(got.Errors(), "set database") {
		t.Errorf("%d %q", got.Code(), got.Errors())
	}
	for want, args := range map[string][]string{
		`--from "soon"`: {"--from", "soon"},
		`--to "x"`:      {"--from", "2001-02", "--to", "x"},
	} {
		got := pzmtest.Run(t, opening(t, &errs, nil), exporting(args...))
		if got.Code() != 1 || !strings.Contains(got.Errors(), want) {
			t.Errorf("%q: %d %q", args, got.Code(), got.Errors())
		}
	}
	got = pzmtest.Run(t, opening(t, &errs, errors.New("no server")),
		exporting())
	if got.Code() != 1 || !strings.Contains(got.Errors(), "no server") {
		t.Errorf("%d %q", got.Code(), got.Errors())
	}
}

// TestMomentsAreTakenWhole reads each way of writing a time.
//
//	tests: moment
//	behaviour: takes a day, month or year from its start to its end
//	ft:id=karl.cmd.export.moments
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestMomentsAreTakenWhole(t *testing.T) {
	t.Parallel()
	at := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	for text, want := range map[string][2]time.Time{
		"2001-02-03": {at(2001, 2, 3), at(2001, 2, 4)},
		"2001-02":    {at(2001, 2, 1), at(2001, 3, 1)},
		"2001":       {at(2001, 1, 1), at(2002, 1, 1)},
		"2001-02-03T04:05": {at(2001, 2, 3).Add(245 * time.Minute),
			at(2001, 2, 3).Add(245 * time.Minute)},
		"2001-02-03T04:05:00Z": {time.Unix(981173100, 0),
			time.Unix(981173100, 0)},
	} {
		from, one := moment("from", text, false)
		to, two := moment("to", text, true)
		if one != nil || two != nil || !from.Equal(want[0]) ||
			!to.Equal(want[1]) {
			t.Errorf("%s: %v to %v", text, from, to)
		}
	}
}
