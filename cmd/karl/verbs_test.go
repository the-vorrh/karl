// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/the-vorrh/karl/internal/client"
	"github.com/the-vorrh/karl/internal/client/clientmock"
	"github.com/the-vorrh/karl/journal"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/puzzlemouth/pzm"
	"github.com/the-vorrh/puzzlemouth/pzmtest"
	"go.uber.org/mock/gomock"
)

// against runs a command line with a karl that a test scripts, and checks
// the folder dialled.
func against(
	t *testing.T, dir string, script func(*clientmock.MockKarl), f pzmtest.Fixture,
) pzmtest.Result {
	t.Helper()
	build := func(ctl *gomock.Controller) *pzm.Tool {
		karl := clientmock.NewMockKarl(ctl)
		script(karl)
		return newWorld(defaults(), func(got, harness string) client.Karl {
			if got != dir || harness != "cli" {
				t.Errorf("dialled %q as %q", got, harness)
			}
			return karl
		}).tool()
	}
	return pzmtest.Run(t, build, f)
}

// TestTheRequestAVerbMakes gives each asking verb all of its flags.
//
//	tests: verbs.find, verbs.pull, verbs.file
//	behaviour: makes the tool's request of the words and flags given
//	ft:id=karl.cmd.verbs.requests
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestTheRequestAVerbMakes(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"find --of ada,bo release plan --from 2001 --to 2002 --by agent " +
			"--all": `{"find":"release plan","who":["ada","bo"],` +
			`"from":"2001","to":"2002","by":"agent","all":true}`,
		"find":                `{}`,
		"find x --lookups":    `{"find":"x","lookups":true}`,
		"file a.go --lookups": `{"file":"a.go","lookups":true}`,
		"pull #1f2e --around 3 --all": `{"all":true,"pull":"#1f2e",` +
			`"around":3}`,
		"pull #1f2e":            `{"pull":"#1f2e"}`,
		"pull #1f2e --around 0": `{"pull":"#1f2e"}`,
		"file a/b.go --of ada --from 2001 --to 2002 --all --tool Edit": `{` +
			`"who":["ada"],"from":"2001","to":"2002","all":true,` +
			`"file":"a/b.go","tool":"Edit"}`,
	} {
		args := append(strings.Fields(line), "--dir", "/k")
		got := against(t, "/k", func(karl *clientmock.MockKarl) {
			karl.EXPECT().Ask(gomock.Any(), []byte(want)).
				Return(serve.Reply{Answer: "the answer"}, nil)
		}, pzmtest.NewFixture(args...))
		if got.Code() != 0 || got.Output() != "the answer\n" {
			t.Errorf("%s: %d %q %q", line, got.Code(), got.Output(),
				got.Errors())
		}
	}
}

// TestWhatCannotBeAskedSaysWhy has each thing go wrong.
//
//	tests: verbs.ask, verbs.folder, number, absent
//	behaviour: fails with the reason, and says what to do when not running
//	anti-test of: TestTheRequestAVerbMakes
//	ft:id=karl.cmd.verbs.refusals
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatCannotBeAskedSaysWhy(t *testing.T) {
	t.Parallel()
	for want, reply := range map[string]struct {
		reply serve.Reply
		err   error
	}{
		"karl is still loading": {serve.Reply{
			Reason: "karl is still loading"}, nil},
		"start it with: karl start": {err: serve.ErrNotRunning},
		"made up":                   {err: errors.New("made up")},
	} {
		got := against(t, "/k", func(karl *clientmock.MockKarl) {
			karl.EXPECT().Ask(gomock.Any(), gomock.Any()).
				Return(reply.reply, reply.err)
		}, pzmtest.NewFixture("find", "--dir", "/k", "x"))
		if got.Code() != 1 || !strings.Contains(got.Errors(), want) {
			t.Errorf("%s: %d %q", want, got.Code(), got.Errors())
		}
	}
	for want, line := range map[string]string{
		"give --dir, or set dir":        "find x",
		"no folder: give --dir":         "update",
		"--around takes a whole number": "pull a --around b --dir /k",
		"--hours takes a whole number":  "slow --hours -1 --dir /k",
		"set dir in ~/.config":          "state",
		"or set dir":                    "stats",
	} {
		got := against(t, "/k", func(*clientmock.MockKarl) {},
			pzmtest.NewFixture(strings.Fields(line)...))
		if got.Code() != 1 || !strings.Contains(got.Errors(), want) {
			t.Errorf("%s: %d %q", line, got.Code(), got.Errors())
		}
	}
}

// configured is a fixture whose config names a folder.
func configured(args ...string) pzmtest.Fixture {
	return pzmtest.NewFixture(args...).WithConfig(fstest.MapFS{
		"karl/config": {Data: []byte("dir /from-config\n")}})
}

// told scripts a karl that answers each question about itself.
func told(karl *clientmock.MockKarl) {
	some := gomock.Any()
	karl.EXPECT().Status(some).AnyTimes().
		Return(serve.Status{Doing: "waiting"}, nil)
	karl.EXPECT().Slow(some, 24, 10).AnyTimes().Return(serve.Slow{
		Stories: []measure.Story{{Name: "made.up"}}}, nil)
	karl.EXPECT().Stats(some).AnyTimes().Return(serve.Stats{
		Size: map[string]int64{"events": 3}}, nil)
}

// TestWhatKarlSaysOfItself prints its state, slow ones and stats, from the
// folder the config names.
//
//	tests: verbs.state, verbs.slow, verbs.stats, verbs.folder
//	behaviour: writes what karl says of itself, finding it by the config
//	ft:id=karl.cmd.verbs.telling
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatKarlSaysOfItself(t *testing.T) {
	t.Parallel()
	for verb, want := range map[string]string{
		"state": "doing: waiting\n", "slow": "made.up", "stats": "events",
	} {
		got := against(t, "/from-config", told, configured(verb))
		if got.Code() != 0 || !strings.Contains(got.Output(), want) {
			t.Errorf("%s: %d %q %q", verb, got.Code(), got.Output(),
				got.Errors())
		}
	}
}

// TestWhatKarlCannotSayOfItself has it absent, and then unable.
//
//	tests: verbs.state, verbs.slow, verbs.stats
//	behaviour: fails when karl is not there or cannot read what it measured
//	anti-test of: TestWhatKarlSaysOfItself
//	ft:id=karl.cmd.verbs.telling_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestWhatKarlCannotSayOfItself(t *testing.T) {
	t.Parallel()
	gone := func(karl *clientmock.MockKarl) {
		some := gomock.Any()
		err := serve.ErrNotRunning
		karl.EXPECT().Status(some).AnyTimes().Return(serve.Status{}, err)
		karl.EXPECT().Slow(some, some, some).AnyTimes().
			Return(serve.Slow{}, err)
		karl.EXPECT().Stats(some).AnyTimes().Return(serve.Stats{}, err)
	}
	unable := func(karl *clientmock.MockKarl) {
		some := gomock.Any()
		karl.EXPECT().Slow(some, some, some).AnyTimes().
			Return(serve.Slow{Reason: "made up"}, nil)
		karl.EXPECT().Stats(some).AnyTimes().
			Return(serve.Stats{Reason: "made up"}, nil)
	}
	for _, c := range []struct {
		verb, want string
		script     func(*clientmock.MockKarl)
	}{
		{"state", "karl start", gone}, {"slow", "karl start", gone},
		{"stats", "karl start", gone}, {"slow", "made up", unable},
		{"stats", "made up", unable},
	} {
		got := against(t, "/from-config", c.script, configured(c.verb))
		if got.Code() != 1 || !strings.Contains(got.Errors(), c.want) {
			t.Errorf("%s: %d %q", c.verb, got.Code(), got.Errors())
		}
	}
}

// TestMCPWithNoFolder starts the shim where nothing says where karl is.
//
//	tests: verbs.mcp, refusing.Ask
//	behaviour: starts with no folder, and says so to what asks
//	ft:id=karl.cmd.verbs.mcp_no_folder
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func TestMCPWithNoFolder(t *testing.T) {
	t.Parallel()
	got := against(t, "", func(*clientmock.MockKarl) {}, pzmtest.NewFixture("mcp"))
	why := errors.New("no folder")
	reply, err := verbs{}.dialling("", why)("h").Ask(t.Context(), nil)
	if got.Code() != 0 || got.Output() != "" || err != nil ||
		reply.Reason != "no folder" || version() != "dev" {
		t.Errorf("%d %q %+v %v", got.Code(), got.Errors(), reply, err)
	}
	var asked string
	v := verbs{dial: func(dir, harness string) client.Karl {
		asked = dir + " " + harness
		return nil
	}}
	v.dialling("/k", nil)("h")
	if asked != "/k h" {
		t.Errorf("dialled %q", asked)
	}
}

// TestTheJournalIsRead reads a journal with two askers, for all and for one.
//
//	tests: verbs.journal
//	behaviour: shows the last questions, or one asker's, with no karl running
//	ft:id=karl.cmd.verbs.journal
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-24
func TestTheJournalIsRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	log := slog.New(journal.Open(dir, time.Now).Handler())
	for _, home := range []string{"/homes/ada", "/homes/bo"} {
		log.Info(journal.Asked, journal.From, home,
			journal.Answer, "told "+home+"\nmore for "+home)
	}
	for line, parts := range map[string][2]string{
		"journal":                    {"told /homes/ada", "more for"},
		"journal --of bo":            {"told /homes/bo", "ada"},
		"journal --answers":          {"more for /homes/ada", "refused"},
		"journal --limit 1 --of ada": {"told /homes/ada", "bo"},
	} {
		got := against(t, dir, func(*clientmock.MockKarl) {},
			pzmtest.NewFixture(append(strings.Fields(line),
				"--dir", dir)...))
		if got.Code() != 0 || !strings.Contains(got.Output(), parts[0]) ||
			strings.Contains(got.Output(), parts[1]) {
			t.Errorf("%s: %d %q %q", line, got.Code(), got.Output(),
				got.Errors())
		}
	}
	bad := against(t, dir, func(*clientmock.MockKarl) {},
		pzmtest.NewFixture("journal", "--limit", "x", "--dir", dir))
	if bad.Code() != 1 {
		t.Errorf("a limit of x gave %d", bad.Code())
	}
}
