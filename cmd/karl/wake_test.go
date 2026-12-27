// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/the-vorrh/karl/internal/client"
	"github.com/the-vorrh/karl/internal/client/clientmock"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/wake"
	"github.com/the-vorrh/karl/wake/wakemock"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"github.com/the-vorrh/puzzlemouth/pzmtest"
	"go.uber.org/mock/gomock"
)

// woke runs karl wake where one session was, in the project -made-ada, with
// a karl that catches up as it is told to.
func woke(t *testing.T, input string, came serve.Came, late, fail error,
	args ...string) pzmtest.Result {
	t.Helper()
	some := gomock.Any()
	build := func(ctl *gomock.Controller) *pzm.Tool {
		karl := clientmock.NewMockKarl(ctl)
		karl.EXPECT().Update(some).AnyTimes().Return(came, late)
		w := newWorld(defaults(),
			func(string, string) client.Karl { return karl })
		w.wakes = func(context.Context, string) (
			wake.Store, func(), error) {
			s := wakemock.NewMockStore(ctl)
			s.EXPECT().Housed(some, "-made-ada").AnyTimes().Return(
				[]store.Housed{{Key: "k", Native: "made",
					Last: time.Unix(1, 0)}}, nil)
			s.EXPECT().Housed(some, "-made-ada", "-made-was").
				AnyTimes().Return([]store.Housed{{Key: "k",
				Native: "made", Last: time.Unix(1, 0)}}, nil)
			s.EXPECT().Latest(some, some, some).AnyTimes()
			return s, func() {}, fail
		}
		return w.tool()
	}
	return pzmtest.Run(t, build, pzmtest.NewFixture(
		append([]string{"wake"}, args...)...).WithInput(input).
		WithConfig(fstest.MapFS{"karl/config": {Data: []byte(
			"dir /k\ndatabase postgres:///made\nperson quill\n")}}))
}

// hooked is what Claude Code tells the hook.
func hooked(source string) string {
	return `{"session_id":"made","transcript_path":` +
		`"/p/-made-ada/made.jsonl","source":"` + source + `"}`
}

// TestWakeTellsWhereAnAgentLeftOff asks by a directory, and as the hook
// after a compaction and on a resume.
//
//	tests: verbs.wake, verbs.woken, project
//	behaviour: writes the page of a place, or nothing on a resume
//	ft:id=karl.cmd.wake.page
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestWakeTellsWhereAnAgentLeftOff(t *testing.T) {
	t.Parallel()
	var fine serve.Came
	got := woke(t, "", fine, nil, nil, "--home", "/made/ada")
	if got.Code() != 0 ||
		!strings.Contains(got.Output(), "the last session here: made") ||
		strings.Contains(got.Output(), "may miss") {
		t.Errorf("%d %q %q", got.Code(), got.Output(), got.Errors())
	}
	got = woke(t, hooked("compact"), fine, nil, nil, "--hook")
	if got.Code() != 0 || !strings.Contains(got.Output(),
		"this session, before it was compacted: made") {
		t.Errorf("%d %q", got.Code(), got.Output())
	}
	got = woke(t, hooked("resume"), fine, nil, nil, "--hook")
	if got.Code() != 0 || got.Output() != "" {
		t.Errorf("resumed: %d %q", got.Code(), got.Output())
	}
}

// TestWakeKnowsAMovedAgentsHomes wakes as Codex does, whose transcripts are
// filed by day, for an agent that has had two homes.
//
//	tests: verbs.wake, homes
//	behaviour: looks where it is told to, not where the transcript is
//	ft:id=karl.cmd.wake.homes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestWakeKnowsAMovedAgentsHomes(t *testing.T) {
	t.Parallel()
	for _, path := range []string{`"/c/12/24/rollout-made.jsonl"`, "null"} {
		input := `{"session_id":"new","source":"startup",` +
			`"transcript_path":` + path + `}`
		got := woke(t, input, serve.Came{}, nil, nil, "--hook",
			"--home", "/made/ada,/made/was")
		if got.Code() != 0 || !strings.Contains(got.Output(),
			"the last session here: made") {
			t.Errorf("%s: %d %q", path, got.Code(), got.Output())
		}
	}
}

// TestWakeSaysWhatIsWrong wakes with karl stopped, with karl in trouble, with
// no database, and by hooks that say nothing of use.
//
//	tests: verbs.wake, verbs.caughtUp
//	behaviour: says a page may be behind, and a hook always ends well
//	anti-test of: TestWakeTellsWhereAnAgentLeftOff
//	ft:id=karl.cmd.wake.wrong
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-24
func TestWakeSaysWhatIsWrong(t *testing.T) {
	t.Parallel()
	fail, there := errors.New("made to fail"), hooked("compact")
	full := serve.Came{Trouble: []string{"the disk is full"}}
	for _, c := range []struct {
		input      string
		came       serve.Came
		late, fail error
		want       string
	}{
		{there, serve.Came{}, serve.ErrNotRunning, nil, "may miss the latest"},
		{there, full, nil, nil, "may miss the latest: the disk is full"},
		{there, serve.Came{}, nil, fail, "cannot say where"},
		{hooked("startup"), serve.Came{}, nil, nil, "no earlier session"},
		{"{}", serve.Came{}, nil, nil, "named no transcript"},
		{"made up", serve.Came{}, nil, nil, "the hook's words"},
	} {
		got := woke(t, c.input, c.came, c.late, c.fail, "--hook")
		if got.Code() != 0 || !strings.Contains(got.Output(), c.want) {
			t.Errorf("%q: %d %q", c.want, got.Code(), got.Output())
		}
	}
	got := woke(t, "", serve.Came{}, nil, fail, "--home", "/made/ada")
	if got.Code() != 1 {
		t.Errorf("by hand it ended with %d", got.Code())
	}
}
