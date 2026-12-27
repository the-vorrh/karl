// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/measure"
	"github.com/the-vorrh/puzzlemouth/pzmtest"
	"github.com/the-vorrh/vulture/generate"
)

// runner runs the built binary.
type runner func(context.Context, []string, string) pzmtest.Result

// fresh builds karl for the test, and returns what runs it and where it
// is. A service it starts does not outlive the test process.
func fresh(t *testing.T) (runner, string) {
	t.Helper()
	run := runner(pzmtest.BuildE2E(t, ".", "."))
	exe := binary(t)
	watched(t, exe)
	return run, exe
}

// watched ends any service run from a binary once this process is gone,
// however it goes: a test killed at its limit reaches no cleanup.
//
// The shell waits on a pipe, which the system closes for a dead process.
// It is in a session of its own, so that killing the group misses it.
func watched(t *testing.T, exe string) {
	t.Helper()
	const script = `cat >/dev/null; pkill -9 -f "^$0 serve"`
	cmd := exec.Command("/bin/sh", "-c", script, regexp.QuoteMeta(exe))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Finding nothing left to end is an error to pkill.
		_ = in.Close()
		_ = cmd.Wait()
	})
}

// binary is where BuildE2E put it, which it does not say: in one of
// the test's own directories. The SDK's client needs a live pipe to it.
func binary(t *testing.T) string {
	t.Helper()
	beside := filepath.Join(filepath.Dir(t.TempDir()), "*", "tool.exe")
	found, err := filepath.Glob(beside)
	if err != nil || len(found) != 1 {
		t.Fatalf("no one binary at %s: %v %v", beside, found, err)
	}
	return found[0]
}

// put writes a file and its directory.
func put(t *testing.T, path, text string) {
	t.Helper()
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = os.WriteFile(path, []byte(text), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// fileRead is a made up line of a transcript, in which a file is read.
const fileRead = `{"type":"assistant","uuid":"made-up-read-1",` +
	`"sessionId":"made-up-read","timestamp":"2020-02-02T10:00:00Z",` +
	`"cwd":"/made/up","message":{"id":"m1","role":"assistant",` +
	`"content":[{"type":"tool_use","id":"t1","name":"Read",` +
	`"input":{"file_path":"/made/up/ledger.go"}}]}}` + "\n"

// history writes two made up claude sessions and a made up conversation, and
// returns the config lines that name them.
func history(t *testing.T) string {
	t.Helper()
	home, archive := t.TempDir(), t.TempDir()
	body, err := generate.Scenario("tools", generate.Plain(1))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(home, "-made-up", "made-up.jsonl"), string(body))
	put(t, filepath.Join(home, "-made-up", "made-up-read.jsonl"), fileRead)
	put(t, filepath.Join(archive, "01-window.md"),
		"<!-- window 1 (2020-01-01T00:00:00Z -- 2020-01-01T00:00:00Z): "+
			"ChatGPT conversation conv-a, made up. -->\n\n"+
			"### 2020-01-01T00:00:00  OPERATOR\n\n"+
			"the quokka is decided\n\n")
	return fmt.Sprintf("home claude %s\narchive made-up %s\n",
		home, archive)
}

// freePort is a loopback port nothing listens on now.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

// scratch makes a home whose config runs karl on made up history, and
// returns karl's folder and database.
func scratch(t *testing.T) (dir, url string) {
	t.Helper()
	dir, url = folder(t), pgtest.Database(t)
	at := t.TempDir()
	put(t, filepath.Join(at, ".config", "karl", "config"), fmt.Sprintf(
		"dir %s\ndatabase %s\nport %d\nmin-free-gb 1\n%s",
		dir, url, freePort(t), history(t)))
	t.Setenv("HOME", at)
	return dir, url
}

// ran runs a command line that must work, and returns what it wrote.
func ran(t *testing.T, run runner, args ...string) string {
	t.Helper()
	got := run(t.Context(), args, "")
	if got.Code() != 0 {
		t.Fatalf("karl %v: %d %s", args, got.Code(), got.Errors())
	}
	return got.Output()
}

// started starts the service, and returns what stops it and waits for the
// process to go, which it does once all it measured is written.
func started(t *testing.T, run runner) (stop func()) {
	t.Helper()
	var pid int
	said := ran(t, run, "start")
	if _, err := fmt.Sscanf(said, "started service %d", &pid); err != nil {
		t.Fatalf("start said %q", said)
	}
	gone := func() bool { return syscall.Kill(pid, 0) != nil }
	t.Cleanup(func() {
		if !gone() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return func() {
		ran(t, run, "stop")
		await(t, "the service to go", gone)
	}
}

// await polls until it is so.
func await(t *testing.T, what string, so func() bool) {
	t.Helper()
	for range 2000 {
		if so() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("gave up waiting for " + what)
}

// harnessed asks karl mcp as a harness does.
func harnessed(t *testing.T, exe, dir string, asked map[string]any) string {
	t.Helper()
	client := mcp.NewClient(
		&mcp.Implementation{Name: "made-up-harness", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.CommandTransport{
		Command: exec.Command(exe, "mcp", "--dir", dir)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := session.CallTool(t.Context(),
		&mcp.CallToolParams{Name: "karl", Arguments: asked})
	if err != nil || got.IsError {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := session.Close(); err != nil {
		t.Error(err)
	}
	return got.Content[0].(*mcp.TextContent).Text
}

// kept checks that what was measured is in the database.
func kept(t *testing.T, url string) {
	t.Helper()
	db, err := measure.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	stats, err := db.Stats(t.Context(), now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range stats {
		names = append(names, s.Name+" "+s.Tags)
	}
	all := strings.Join(names, "\n")
	for _, want := range []string{
		"serve.answer harness=cli", "serve.answer harness=made-up-harness",
		"serve.answer/work harness=cli", "tool.find ", "serve.pass ",
		"serve.pass/collect ", "collect.source platform=claude",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no times for %q in:\n%s", want, all)
		}
	}
}

// TestE2EAskedBothWays runs the built binary: starts it on made up history,
// asks it as a harness and at the command line, and stops it.
//
//	tests: main, run, service.start, shim.Run
//	behaviour: the built karl gives one answer both ways and keeps its times
//	ft:id=karl.cmd.e2e.both_ways
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=env-gated;postgres;temp-files;env;child-process
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestE2EAskedBothWays(t *testing.T) {
	// The binary is built while Postgres starts.
	run, exe := fresh(t)
	<-serving
	dir, url := scratch(t)
	absent := run(t.Context(), []string{"find", "--dir", dir, "x"}, "")
	if absent.Code() != 1 || !strings.Contains(absent.Errors(), "karl start") {
		t.Errorf("not running: %d %q", absent.Code(), absent.Errors())
	}
	stop := started(t, run)
	await(t, "karl to read everything", func() bool {
		said := ran(t, run, "state", "--dir", dir)
		return strings.Contains(said, "read: 3 sources") &&
			!strings.Contains(said, "behind") &&
			!strings.Contains(said, "not yet")
	})
	tool := harnessed(t, exe, dir, map[string]any{"find": "quokka"})
	line := ran(t, run, "find", "--dir", dir, "quokka")
	if line != tool+"\n" || !strings.Contains(tool, "quokka is decided") {
		t.Errorf("as a tool %q, at the command line %q", tool, line)
	}
	calls := ran(t, run, "file", "--dir", dir, "ledger.go")
	if !strings.HasPrefix(calls, "1 call") {
		t.Errorf("the calls that named a file: %q", calls)
	}
	byID(t, run, dir)
	stop()
	kept(t, url)
}

// byID asks for one session by its id, the ways one is given, and by an id
// no session has.
func byID(t *testing.T, run runner, dir string) {
	t.Helper()
	for _, id := range []string{"made-up-read", "claude:made-up-read",
		"made-up-r"} {
		got := ran(t, run, "file", "--dir", dir, "--of", id, "ledger.go")
		if !strings.HasPrefix(got, "1 call") {
			t.Errorf("by %q: %q", id, got)
		}
	}
	got := ran(t, run, "find", "--dir", dir, "--of", "made-up-gone", "x")
	if !strings.HasPrefix(got, "no name or session") {
		t.Errorf("an id no session has: %q", got)
	}
}

// caughtUp waits until karl says it has read everything.
func caughtUp(t *testing.T, run runner, dir string) {
	t.Helper()
	await(t, "karl to read everything", func() bool {
		said := ran(t, run, "state", "--dir", dir)
		return strings.Contains(said, "read: 3 sources") &&
			!strings.Contains(said, "behind") &&
			!strings.Contains(said, "not yet")
	})
}

// keyed rewrites the home's config with a line more.
func keyed(t *testing.T, line string) {
	t.Helper()
	at := filepath.Join(os.Getenv("HOME"), ".config", "karl", "config")
	text, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	put(t, at, string(text)+line+"\n")
}

// TestE2EBackedUpAndRestored backs karl up while it serves, without a key
// and with one, restores it into an empty database, and asks the restored
// one the same.
//
//	tests: main, keeping.backup, keeping.check, keeping.restore
//	behaviour: a restored karl answers as the one backed up did
//	ft:id=karl.cmd.e2e.backup
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=env-gated;postgres;temp-files;env;child-process
//	ft:objective=none
//	ft:no-antitest=TestABackupThatCannotBeMadeSaysWhy
//	added: 2026-12-23
func TestE2EBackedUpAndRestored(t *testing.T) {
	run, _ := fresh(t)
	<-serving
	public, private := keyFiles(t)
	dir, _ := scratch(t)
	stop := started(t, run)
	caughtUp(t, run, dir)
	found := ran(t, run, "find", "--dir", dir, "quokka")
	calls := ran(t, run, "file", "--dir", dir, "ledger.go")
	// With no key it is not encrypted, and then, with one, it is.
	plain := filepath.Join(t.TempDir(), "karl.plain")
	said := ran(t, run, "backup", "--into", plain)
	if !strings.Contains(said, "not encrypted: no backup-key is set") {
		t.Error("said of the plain one:", said)
	}
	if s := ran(t, run, "backup", "--check", plain); !strings.Contains(s,
		"is whole") {
		t.Error("checked:", s)
	}
	keyed(t, "backup-key "+public)
	into := filepath.Join(t.TempDir(), "karl.backup")
	said = ran(t, run, "backup", "--into", into)
	stop()
	checked := run(t.Context(), []string{"backup", "--check", into}, private)
	if checked.Code() != 0 || !strings.Contains(checked.Output(),
		"is whole") {
		t.Fatal(said, checked.Code(), checked.Errors())
	}
	// A second karl, whose database is empty and whose sources are the
	// same, which the marks restored keep it from reading again.
	again, url := folder(t), pgtest.Database(t)
	at := filepath.Join(os.Getenv("HOME"), ".config", "karl", "config")
	config, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(config), "\n")
	lines[0], lines[1] = "dir "+again, "database "+url
	put(t, at, strings.Join(lines, "\n"))
	// The one with no key is restored, which asks for none.
	got := run(t.Context(), []string{"restore", "--from", plain}, "")
	if got.Code() != 0 {
		t.Fatal(got.Code(), got.Errors())
	}
	over := run(t.Context(), []string{"restore", "--from", into}, private)
	if over.Code() != 1 || !strings.Contains(over.Errors(), "not empty") {
		t.Error("restored over itself:", over.Code(), over.Errors())
	}
	stop = started(t, run)
	caughtUp(t, run, again)
	if now := ran(t, run, "find", "--dir", again, "quokka"); now != found {
		t.Errorf("found %q, was %q", now, found)
	}
	now := ran(t, run, "file", "--dir", again, "ledger.go")
	if now != calls {
		t.Errorf("the calls are %q, were %q", now, calls)
	}
	stop()
	if left := skipped(t, url); left != 3 {
		t.Errorf("%d of 3 sources were left on their marks", left)
	}
}

// skipped is how many sources were left unread for their marks, as measured.
func skipped(t *testing.T, url string) int64 {
	t.Helper()
	db, err := measure.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	stats, err := db.Stats(t.Context(), now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var left int64
	for _, s := range stats {
		if strings.HasPrefix(s.Name, "collect.source") {
			left += s.Counts["unchanged"]
		}
	}
	return left
}
