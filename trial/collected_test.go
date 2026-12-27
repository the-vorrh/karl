// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package trial_test

// What karl and its Postgres hold while collecting one large source, from
// nothing, again when it has grown, and when it is replaced.

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/the-vorrh/karl/internal/footprint"
	"github.com/the-vorrh/karl/serve"
)

// collectMB are the sizes of BenchmarkCollected's sources, collectPG the
// settings its Postgres runs with, collectWhat the cases run,
// collectExe a karl already built, in place of building this one, and
// collectURL what is added to the url karl has for its database.
var (
	collectMB = flag.String("collect-mb", "60,250",
		"MB of each source of BenchmarkCollected")
	collectPG = flag.String("collect-pg", "shared_buffers=16MB",
		"settings of BenchmarkCollected's Postgres, name=value;...")
	collectWhat = flag.String("collect-what", "session,archive",
		"cases: session, load, archive, rewrite, large, codex, gemini")
	collectExe = flag.String("collect-exe", "",
		"a karl to measure, in place of this tree's")
	collectURL = flag.String("collect-url", "",
		"added to the url karl has, as &name=value")
)

// karl is a built karl, its config, and its database.
type karl struct {
	exe, home, dir string
	db             *footprint.Cluster
	cmd            *exec.Cmd
}

// configured makes a database and a home whose config has karl collect
// from what the line names.
func configured(b *testing.B, exe, from string) *karl {
	b.Helper()
	db, err := footprint.Start(*collectPG)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(db.Stop)
	dir, err := os.MkdirTemp("/tmp", "kfd")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = os.RemoveAll(dir) })
	k := &karl{exe: exe, home: b.TempDir(), dir: dir, db: db}
	text := fmt.Sprintf("dir %s\ndatabase %s\nport %d\nmin-free-gb 1\n%s\n",
		dir, db.URL()+*collectURL, freePort(b), from)
	config := filepath.Join(k.home, ".config", "karl", "config")
	err = os.MkdirAll(filepath.Dir(config), 0o700)
	if err == nil {
		err = os.WriteFile(config, []byte(text), 0o600)
	}
	if err != nil {
		b.Fatal(err)
	}
	return k
}

// freePort is a port nothing has.
func freePort(b *testing.B) int {
	b.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// start runs the service.
func (k *karl) start(b *testing.B) {
	b.Helper()
	k.cmd = exec.Command(k.exe, "serve")
	k.cmd.Env = append(os.Environ(), "HOME="+k.home, "GOMAXPROCS=2")
	k.cmd.Stdout, k.cmd.Stderr = os.Stderr, os.Stderr
	if err := k.cmd.Start(); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(k.stop)
}

// stop ends the service and waits for it.
func (k *karl) stop() {
	if k.cmd != nil && k.cmd.ProcessState == nil {
		_ = k.cmd.Process.Signal(syscall.SIGTERM)
		_ = k.cmd.Wait()
	}
}

// events is how many events the database has.
func (k *karl) events(b *testing.B) int {
	b.Helper()
	got, err := k.db.Query("SELECT count(*) FROM events")
	n, _ := strconv.Atoi(got)
	if err != nil {
		return 0
	}
	return n
}

// until waits for karl to have more events than it did and be up to date.
func (k *karl) until(b *testing.B, more int) {
	b.Helper()
	client := serve.NewClient(k.dir)
	for start := time.Now(); time.Since(start) < 30*time.Minute; {
		got, err := client.Status(context.Background())
		if err == nil && !got.Current.IsZero() && got.Doing == "waiting" &&
			k.events(b) > more {
			if len(got.Failures) > 0 {
				b.Fatalf("karl failed: %+v", got.Failures)
			}
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	b.Fatal("karl never caught up")
}

// during watches karl until it has more events than it did, and reports.
func (k *karl) during(b *testing.B, what string, bytes, more int) {
	b.Helper()
	done := k.db.Watch(k.cmd.Process.Pid)
	start := time.Now()
	k.until(b, more)
	took, held := time.Since(start), done()
	b.Logf("  %s: peak %v; %v, %.1f MB/s, %d events", what, held,
		took.Round(time.Second/10), float64(bytes)/1e6/took.Seconds(),
		k.events(b))
}

// rest says what karl holds soon after it has finished, and again once the
// idle connections to its database have been let go.
func (k *karl) rest(b *testing.B) {
	b.Helper()
	for _, after := range []time.Duration{5, 40} {
		time.Sleep(after * time.Second)
		b.Logf("  at rest, %d s on: %v", after, k.db.Now(k.cmd.Process.Pid))
	}
}

// restarted loads, then starts karl afresh, so that a second change is
// measured without the first load's peak.
func (k *karl) restarted(b *testing.B) int {
	b.Helper()
	k.stop()
	had := k.events(b)
	k.start(b)
	k.until(b, had-1)
	k.rest(b)
	return had
}

// fromSession measures a transcript collected, and then grown.
func fromSession(b *testing.B, exe string, mb int) {
	projects := b.TempDir()
	bytes := sessionFile(b, projects, mb*1e6, 1)
	k := configured(b, exe, "home claude "+projects)
	b.Logf("a transcript of %d MB", bytes/1e6)
	k.start(b)
	k.during(b, "first load, appending", bytes, 0)
	k.rest(b)
	had := k.restarted(b)
	more := sessionFile(b, projects, 100_000, 2)
	k.during(b, "read again, grown", bytes+more, had)
}

// fromArchive measures a conversation loaded from the archive, and then
// replaced because a file of it changed.
func fromArchive(b *testing.B, exe string, mb int) {
	dir := b.TempDir()
	files, bytes := archiveFiles(b, dir, mb*1e6, 7)
	k := configured(b, exe, "archive made "+dir)
	b.Logf("an archive of %d MB in %d files", bytes/1e6, files)
	k.start(b)
	k.during(b, "first load, from the archive", bytes, 0)
	k.rest(b)
	had := k.restarted(b)
	more := talking(9)
	more.at = more.at.AddDate(1, 0, 0)
	archiveFile(b, dir, files+1, more, 1000)
	k.during(b, "replaced, one file more", bytes, had)
}

// rewritten loads an archive, rewrites every file of it with other words, and
// measures the replace and what it leaves the database to clear up.
func rewritten(b *testing.B, exe string, mb int) {
	dir, next := b.TempDir(), b.TempDir()
	files, bytes := archiveFiles(b, dir, mb*1e6, 7)
	k := configured(b, exe, "archive made "+dir)
	b.Logf("an archive of %d MB, then rewritten", bytes/1e6)
	k.start(b)
	k.until(b, 0)
	had := k.restarted(b)
	archiveFiles(b, next, mb*1e6, 8)
	before := k.pg(b, "SELECT pg_current_wal_lsn()")
	held := k.pg(b, "SELECT pg_database_size(current_database())")
	for i := range files {
		name := fmt.Sprintf("%02d-window.md", i+1)
		if err := os.Rename(filepath.Join(next, name),
			filepath.Join(dir, name)); err != nil {
			b.Fatal(err)
		}
	}
	k.changed(b, "replaced, all of it new", bytes, had)
	k.upkeep(b, before, held)
}

// pg is one value from karl's database.
func (k *karl) pg(b *testing.B, sql string) string {
	b.Helper()
	got, err := k.db.Query(sql)
	if err != nil {
		b.Fatal(err)
	}
	return got
}

// changed watches karl until a replace of what it had is done, which shows
// as new event ids past all there were.
func (k *karl) changed(b *testing.B, what string, bytes, had int) {
	b.Helper()
	const latest = "SELECT coalesce(max(id), 0) FROM events"
	last, _ := strconv.Atoi(k.pg(b, latest))
	done := k.db.Watch(k.cmd.Process.Pid)
	start := time.Now()
	for n := last; n <= last; n, _ = strconv.Atoi(k.pg(b, latest)) {
		time.Sleep(200 * time.Millisecond)
	}
	k.until(b, 0)
	b.Logf("  %s: peak %v; %v", what, done(),
		time.Since(start).Round(time.Second/10))
}

// upkeep says what a long replace wrote and left dead, and what a vacuum
// of it holds.
func (k *karl) upkeep(b *testing.B, lsn, size string) {
	b.Helper()
	time.Sleep(2 * time.Second)
	wal := k.pg(b, "SELECT pg_wal_lsn_diff(pg_current_wal_lsn(), '"+
		lsn+"')/1e6")
	dead := k.pg(b, "SELECT coalesce(sum(n_dead_tup), 0) "+
		"FROM pg_stat_user_tables")
	churn := k.pg(b, "SELECT coalesce(sum(n_tup_upd + n_tup_del), 0) "+
		"FROM pg_stat_user_tables")
	after := k.pg(b, "SELECT pg_database_size(current_database())")
	done := k.db.Watch(k.cmd.Process.Pid)
	k.pg(b, "VACUUM (ANALYZE)")
	was, _ := strconv.Atoi(size)
	is, _ := strconv.Atoi(after)
	b.Logf("  it wrote %.6s MB of WAL and %s rows updated or deleted, "+
		"%s of them still dead; database %d to %d MB; vacuum: peak %v",
		wal, churn, dead, was/1e6, is/1e6, done())
}

// huge loads one very large item, from a transcript and from an archive.
func huge(b *testing.B, exe string, _ int) {
	const size = 15 << 20
	projects, dir := b.TempDir(), b.TempDir()
	for what, made := range map[string]struct {
		from  string
		bytes int
	}{
		"transcript": {"home claude " + projects,
			largeSession(b, projects, size)},
		"archive": {"archive made " + dir, largeArchive(b, dir, 16<<20)},
	} {
		k := configured(b, exe, made.from)
		b.Logf("one item of 16 MB in a %s", what)
		k.start(b)
		k.during(b, "first load", made.bytes, 0)
		k.rest(b)
		k.stop()
	}
}

// other measures a harness that is not Claude Code.
func other(name string, write func(testing.TB, string, int) int,
) func(*testing.B, string, int) {
	return func(b *testing.B, exe string, mb int) {
		home := b.TempDir()
		bytes := write(b, home, mb*1e6)
		k := configured(b, exe, "home "+name+" "+home)
		b.Logf("a %s session of %d MB", name, bytes/1e6)
		k.start(b)
		k.during(b, "first load", bytes, 0)
		k.rest(b)
		k.stop()
	}
}

// loaded measures a transcript's first load alone, and the rest after it.
func loaded(b *testing.B, exe string, mb int) {
	projects := b.TempDir()
	bytes := sessionFile(b, projects, mb*1e6, 1)
	k := configured(b, exe, "home claude "+projects)
	b.Logf("a transcript of %d MB", bytes/1e6)
	k.start(b)
	k.during(b, "first load", bytes, 0)
	k.rest(b)
	k.stop()
}

// cases are what BenchmarkCollected can measure.
var cases = map[string]func(*testing.B, string, int){
	"session": fromSession, "archive": fromArchive, "rewrite": rewritten,
	"load":  loaded,
	"large": huge, "codex": other("codex", rollout),
	"gemini": other("gemini", chat),
}

// program is the karl to measure.
func program(b *testing.B) string {
	b.Helper()
	if *collectExe != "" {
		return *collectExe
	}
	exe := filepath.Join(b.TempDir(), "karl")
	out, err := exec.Command("go", "build", "-o", exe, "../cmd/karl").
		CombinedOutput()
	if err != nil {
		b.Fatal(err, string(out))
	}
	return exe
}

// measure runs each case asked for at one size.
func measureAt(b *testing.B, exe, size string) {
	b.Helper()
	mb, err := strconv.Atoi(strings.TrimSpace(size))
	if err != nil || mb <= 0 {
		b.Fatalf("-collect-mb %q", size)
	}
	for _, what := range strings.Split(*collectWhat, ",") {
		if cases[what] == nil {
			b.Fatalf("-collect-what %q", what)
		}
		cases[what](b, exe, mb)
	}
}

// BenchmarkCollected measures what karl and its Postgres hold together
// while large sources are collected. Run it with -benchtime=1x -v.
//
//	tests: serve.Server, collect.Run, store.Put, store.ReplaceFrom
//	behaviour: reports peak and resting memory of karl and its database
//	ft:id=karl.trial.collected.memory
//	ft:role=performance
//	ft:inputs=seeded-rng:1
//	ft:constraints=postgres;darwin;short-gated
//	ft:objective=compactness
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkCollected(b *testing.B) {
	if testing.Short() {
		b.Skip("large")
	}
	exe := program(b)
	for b.Loop() {
		for _, size := range strings.Split(*collectMB, ",") {
			measureAt(b, exe, size)
		}
	}
}
