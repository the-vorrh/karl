// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package pgtest

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// asChild, set in the environment, has the test binary stand for a test run
// with a server: "stop" ends it in order, and "stay" waits to be killed.
const asChild = "KARL_PGTEST_CHILD"

// says is what a child's lines to its parent begin with.
const says = "pgtest-child: "

// TestMain runs the tests, or as a child a server.
//
//	tests: Start
//	behaviour: stands for a test run with a server of its own
//	ft:id=karl.internal.pgtest.main
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=env-gated;postgres
//	ft:objective=none
//	ft:no-antitest=harness
//	added: 2026-12-23
func TestMain(m *testing.M) {
	how := os.Getenv(asChild)
	if how == "" {
		os.Exit(m.Run())
	}
	reaped = func(dir string) { fmt.Println(says + "made " + dir) }
	stop := Start()
	if cluster.missing != "" || cluster.broken != nil {
		fmt.Println(says+"no server:", cluster.missing, cluster.broken)
		stop()
		os.Exit(1)
	}
	fmt.Println(says + "up")
	if how == "stay" {
		time.Sleep(time.Hour)
	}
	stop()
	os.Exit(0)
}

// child is a test run in a process group of its own, and what it says.
type child struct {
	cmd   *exec.Cmd
	lines *bufio.Scanner
	dir   string
}

// begin starts a child, and reads where its server is being made.
func begin(t *testing.T, how string) *child {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), asChild+"="+how)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	c := &child{cmd: cmd, lines: bufio.NewScanner(out)}
	c.dir = c.hear(t, "made ")
	return c
}

// hear reads on to the line beginning so, and gives the rest of it.
func (c *child) hear(t *testing.T, so string) string {
	t.Helper()
	for c.lines.Scan() {
		line := c.lines.Text()
		if rest, ok := strings.CutPrefix(line, says+so); ok {
			return rest
		}
		if strings.HasPrefix(line, says+"no server") {
			if strings.Contains(line, "no postgres") {
				t.Skip(line)
			}
			t.Fatal(line)
		}
	}
	t.Fatal("the child ended before saying", so, c.lines.Err())
	return ""
}

// held reads the lock file of whatever postgres is in a folder: its process,
// which is below zero while initdb has postgres lay the folder out, and its
// shared memory segment, which is empty until it has one.
func held(dir string) (pid int, segment string) {
	at := filepath.Join(dir, "data", "postmaster.pid")
	says, err := os.ReadFile(at)
	if err != nil {
		return 0, ""
	}
	lines := strings.Split(string(says), "\n")
	pid, err = strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil {
		return 0, ""
	}
	if len(lines) > 6 {
		if key := strings.Fields(lines[6]); len(key) == 2 {
			segment = key[1]
		}
	}
	return pid, segment
}

// server is the process of the server in a folder, or zero when there is
// none yet.
func server(dir string) int {
	pid, _ := held(dir)
	return max(pid, 0)
}

// released fails if a shared memory segment is still on the machine.
func released(t *testing.T, segment string) {
	t.Helper()
	listed, err := exec.Command("ipcs", "-m").Output()
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(listed)) {
		if f := strings.Fields(line); len(f) > 1 && f[1] == segment {
			t.Error("a segment is left:", line)
		}
	}
}

// gone waits until a folder and the server that was in it are no more.
func gone(t *testing.T, dir string, pid int) {
	t.Helper()
	var there error
	alive := false
	for range 400 {
		_, there = os.Stat(dir)
		alive = pid != 0 && syscall.Kill(pid, 0) == nil
		if errors.Is(there, fs.ErrNotExist) && !alive {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("%s is left (%v), its server %d alive: %v",
		dir, there, pid, alive)
}

// TestARunThatEndsLeavesNoServer has a child start a server and stop it.
//
//	tests: Start
//	behaviour: the server and its folder are gone once stopped
//	ft:id=karl.internal.pgtest.stopped
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=env-gated;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestARunThatEndsLeavesNoServer(t *testing.T) {
	t.Parallel()
	c := begin(t, "stop")
	c.hear(t, "up")
	gone(t, c.dir, server(c.dir))
}

// TestAKilledRunLeavesNoServer kills a child's whole process group, as a
// test runner that has waited long enough does: before there is a server,
// while it starts, and once it is up.
//
//	tests: reap
//	behaviour: a killed run's server and folder are gone soon after
//	anti-test of: TestARunThatEndsLeavesNoServer
//	ft:id=karl.internal.pgtest.killed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=env-gated;postgres
//	ft:objective=none
//	added: 2026-12-23
func TestAKilledRunLeavesNoServer(t *testing.T) {
	t.Parallel()
	for when, wait := range map[string]func(*testing.T, *child){
		"before there is a server": func(*testing.T, *child) {},
		// The server writes its number while pg_ctl still waits. Were
		// it up by the time that is seen, the same must hold.
		"while it starts": func(t *testing.T, c *child) {
			for range 6000 {
				if server(c.dir) != 0 {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("no server began")
		},
		"once it is up": func(t *testing.T, c *child) { c.hear(t, "up") },
	} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			c := begin(t, "stay")
			wait(t, c)
			pid := server(c.dir)
			if err := syscall.Kill(-c.cmd.Process.Pid,
				syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			_ = c.cmd.Wait()
			gone(t, c.dir, pid)
		})
	}
}

// TestAKilledRunLeavesNoSegment kills a child's whole process group while
// initdb has a postgres at work, which holds a shared memory segment. One
// killed there would leave it on the machine for good.
//
//	tests: layOut
//	behaviour: initdb outlives a killed run, and its segment is given back
//	anti-test of: TestARunThatEndsLeavesNoServer
//	ft:id=karl.internal.pgtest.segment-kept
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=env-gated;postgres
//	ft:objective=none
//	added: 2026-12-27
func TestAKilledRunLeavesNoSegment(t *testing.T) {
	t.Parallel()
	c := begin(t, "stay")
	pid, segment := 0, ""
	for range 30000 {
		if pid, segment = held(c.dir); segment != "" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if pid >= 0 || segment == "" {
		t.Fatal("initdb was not seen at work:", pid, segment)
	}
	err := syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.cmd.Wait()
	gone(t, c.dir, 0)
	released(t, segment)
}

// TestNoSegmentIsSaidPlainly explains what postgres says when the machine
// has no segment left, and leaves every other failure as it was.
//
//	tests: explain, inUse
//	behaviour: names the want of a segment and where to look, and only then
//	anti-test of: TestARunThatEndsLeavesNoServer
//	ft:id=karl.internal.pgtest.segments
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestNoSegmentIsSaidPlainly(t *testing.T) {
	t.Parallel()
	said := errors.New("initdb: exit status 1: FATAL:  could not " +
		"create shared memory segment: No space left on device")
	other := errors.New("pg_ctl: exit status 1")
	for _, got := range []error{explain(said, nil),
		explain(other, []byte("FATAL:  "+noSegment))} {
		if !strings.Contains(got.Error(), "ipcs -m -a") ||
			!strings.Contains(got.Error(), "/tmp/karl*") {
			t.Error(got)
		}
	}
	if !errors.Is(explain(said, nil), said) || explain(other, nil) != other ||
		explain(nil, []byte(noSegment)) != nil {
		t.Error("another failure, or none, was told as that one")
	}
	const listed = "IPC status\nT ID KEY\nShared Memory:\n" +
		"m 1 0x1 --rw-------\nm 2 0x2 --rw-------\n\n"
	if n := inUse(listed); n != 2 {
		t.Error(n, "in use")
	}
}
