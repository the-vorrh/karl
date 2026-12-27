// Package pgtest gives tests a throwaway Postgres server of their own, on a
// socket with no network. A package's TestMain calls Start, and each test
// that wants somewhere to write calls Fresh.
//
// Fresh is a new schema in one database, which costs a few milliseconds;
// Database is a database of its own, which costs ten times that.
package pgtest

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5"
)

// cluster is the one server a test process has.
var cluster struct {
	// dir holds the data and the socket. It is short for the socket's sake.
	dir string
	// missing says why there is no server to test against.
	missing string
	// broken is why a server that should have started did not.
	broken error
	// made counts the places given out, to name the next.
	made atomic.Int64
	// shard has each database of Fresh made once.
	shard [shards]sync.Once
	// admin makes them, on one connection that stays open.
	admin struct {
		sync.Mutex
		conn *pgx.Conn
	}
}

// shards is how many databases Fresh spreads its schemas over. An advisory
// lock is a database's own, so schemas in one take turns to be laid out,
// and tests that each lay one out stand in that line.
const shards = 8

// reaper stops the server and removes it once its input closes. That also
// happens if the test process panics or is killed, so nothing is left.
//
// A run that ends in order says it is done. One that was killed says
// nothing, and may have left a server still coming up, which the reaper
// tries to stop for some seconds before it gives up and removes it all.
const reaper = `trap "" INT TERM HUP
said=$(cat)
tries=50
[ "$said" = done ] && tries=1
until "$0" -D "$1/data" -m immediate -w stop >/dev/null 2>&1; do
	tries=$((tries-1))
	[ "$tries" -gt 0 ] || break
	sleep 0.1
done
rm -rf "$1"`

// reaped, when a test sets it, is told the server's folder once the reaper
// waits on it, before there is a server.
var reaped func(dir string)

// Start makes the server, and returns what stops and removes it. Without a
// Postgres to run, it leaves Fresh to skip the tests that need one.
func Start() (stop func()) {
	bin := cmp.Or(os.Getenv("KARL_PG_BIN"),
		"/opt/homebrew/opt/postgresql@18/bin")
	// #nosec G703 -- KARL_PG_BIN is the tester's choice of postgres
	if _, err := os.Stat(filepath.Join(bin, "initdb")); err != nil {
		cluster.missing = "no postgres in " + bin + "; set KARL_PG_BIN"
		return func() {}
	}
	cluster.dir, cluster.broken = os.MkdirTemp("/tmp", "karl")
	if cluster.broken != nil {
		return func() {}
	}
	end, held, err := reap(filepath.Join(bin, "pg_ctl"), cluster.dir)
	if err == nil {
		if reaped != nil {
			reaped(cluster.dir)
		}
		err = boot(bin, cluster.dir, held)
	}
	// #nosec G304 -- the log of the server just made
	log, _ := os.ReadFile(filepath.Join(cluster.dir, "log"))
	cluster.broken = explain(err, log)
	return func() { end(err == nil) }
}

// reap starts the reaper. It returns what sets it to work and waits, told
// whether all went in order, and the end of the pipe it listens on, which
// keeps it waiting for whoever else is given it. The reaper is in a session
// of its own, so that what kills the test run and all its group leaves it.
func reap(ctl, dir string) (func(inOrder bool), *os.File, error) {
	// #nosec G204 G702 -- a fixed script, given the paths as arguments
	cmd := exec.Command("/bin/sh", "-c", reaper, ctl, dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	hears, held, err := os.Pipe()
	if err != nil {
		return func(bool) {}, nil, err
	}
	cmd.Stdin = hears
	err = cmd.Start()
	_ = hears.Close()
	if err != nil {
		_ = held.Close()
		return func(bool) {}, nil, err
	}
	return func(inOrder bool) {
		if inOrder {
			_, _ = held.WriteString("done")
		}
		_ = held.Close()
		_ = cmd.Wait()
	}, held, nil
}

// noSegment is what postgres says when it can have no shared memory.
const noSegment = "could not create shared memory segment"

// explain says plainly that a server could not start for want of a
// segment, how many are in use and where to look.
func explain(err error, log []byte) error {
	if err == nil || !strings.Contains(err.Error()+string(log), noSegment) {
		return err
	}
	return fmt.Errorf("pgtest: no shared memory segment is to be had%s. "+
		"servers left by killed test runs may hold them: look at "+
		"`ipcs -m -a`, and for postgres processes with their data "+
		"in /tmp/karl*: %w", segments(), err)
}

// segments says how many shared memory segments are in use and how many
// there can be, where the system tells.
func segments() string {
	used, one := exec.Command("ipcs", "-m").Output()
	most, two := exec.Command("sysctl", "-n", "kern.sysv.shmmni").Output()
	if one != nil || two != nil {
		return ""
	}
	return fmt.Sprintf(" (%d of %s in use)", inUse(string(used)),
		strings.TrimSpace(string(most)))
}

// inUse counts the segments in what ipcs -m lists, a line each.
func inUse(listed string) int {
	n := 0
	for line := range strings.Lines(listed) {
		if strings.HasPrefix(line, "m ") {
			n++
		}
	}
	return n
}

// boot lays out a cluster and starts it.
func boot(bin, dir string, held *os.File) error {
	data := filepath.Join(dir, "data")
	if err := layOut(filepath.Join(bin, "initdb"), dir, held); err != nil {
		return err
	}
	// Nothing here has to survive, so nothing waits to be made safe.
	options := "-F -c listen_addresses='' -c synchronous_commit=off" +
		" -c full_page_writes=off -c wal_level=minimal" +
		" -c max_wal_senders=0 -k " + dir
	// #nosec G204 G702 -- a postgres program in the folder the tester set
	cmd := exec.Command(filepath.Join(bin, "pg_ctl"), "-D", data, "-w",
		"-l", filepath.Join(dir, "log"), "-o", options, "start")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	return said(cmd, err, out)
}

// layOut runs initdb. The postgres it runs holds a shared memory segment,
// and one killed outright leaves that behind for good, where the machine
// has 32 in all.
//
// So initdb is in a session of its own, which what kills the test run does
// not reach. It writes to a file, not to a run that may be gone. And it
// holds what the reaper listens on, so that nothing is removed until it
// has ended.
func layOut(initdb, dir string, held *os.File) error {
	at := filepath.Join(dir, "initdb.log")
	// #nosec G304 -- a file in the folder just made
	log, err := os.Create(at)
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()
	// #nosec G204 G702 -- a postgres program in the folder the tester set
	cmd := exec.Command(initdb, "-D", filepath.Join(dir, "data"),
		"-U", "karl", "-A", "trust", "-E", "UTF8",
		"--locale=C", "--no-sync")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout, cmd.Stderr = log, log
	cmd.ExtraFiles = []*os.File{held}
	err = cmd.Run()
	// #nosec G304 -- the file just written
	out, _ := os.ReadFile(at)
	return said(cmd, err, out)
}

// said is a program's failure with what the program said, or nil.
func said(cmd *exec.Cmd, err error, out []byte) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w: %s", filepath.Base(cmd.Path), err, out)
}

// address is the url of one database on the test server.
func address(database string) string {
	return "postgres://karl@/" + database + "?sslmode=disable&host=" +
		cluster.dir
}

// Fresh makes an empty schema and returns the url of a connection that
// works in it. Its name is the connection's application_name too, by which
// a test can tell its own connections from those of others.
func Fresh(t testing.TB) string {
	t.Helper()
	ready(t)
	n := cluster.made.Add(1)
	name, shard := fmt.Sprintf("s%d", n), shardOf(t, n%shards)
	Execute(t, address(shard), "CREATE SCHEMA "+name)
	return address(shard) + "&search_path=" + name +
		"&application_name=" + name
}

// shardOf is the n-th database of Fresh, made the first time it is asked.
func shardOf(t testing.TB, n int64) string {
	t.Helper()
	name := fmt.Sprintf("shared%d", n)
	cluster.shard[n].Do(func() {
		administer(t, "CREATE DATABASE "+name)
	})
	return name
}

// Database makes an empty database of its own and returns its url, for what
// a schema does not keep apart.
func Database(t testing.TB) string {
	t.Helper()
	ready(t)
	name := fmt.Sprintf("d%d", cluster.made.Add(1))
	administer(t, "CREATE DATABASE "+name)
	return address(name)
}

// ready skips or fails a test that has no server.
func ready(t testing.TB) {
	t.Helper()
	if cluster.missing != "" {
		t.Skip(cluster.missing)
	}
	if cluster.broken != nil {
		t.Fatal(cluster.broken)
	}
}

// administer runs a statement on the one connection that makes databases,
// opening it first if need be.
func administer(t testing.TB, sql string) {
	t.Helper()
	cluster.admin.Lock()
	defer cluster.admin.Unlock()
	ctx := context.Background()
	if cluster.admin.conn == nil {
		conn, err := pgx.Connect(ctx, address("postgres"))
		if err != nil {
			t.Fatal(err)
		}
		cluster.admin.conn = conn
	}
	if _, err := cluster.admin.conn.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
}

// Execute runs one statement on a connection of its own.
func Execute(t testing.TB, url, sql string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
}
