// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall_test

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
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/recall"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/store"
	"github.com/the-vorrh/karl/stream"
)

// footprint are the sizes of BenchmarkFootprint, in events, and pgset the
// settings its Postgres runs with.
var (
	footprint = flag.String("footprint", "7000,14000,28000",
		"events at each size of BenchmarkFootprint")
	pgset = flag.String("pgset", "",
		"settings of BenchmarkFootprint's Postgres, name=value;...")
	pool = flag.String("pool", "",
		"added to the url karl has, as pool_max_conns=3")
)

// pgbin is where Postgres's programs are.
const pgbin = "/opt/homebrew/opt/postgresql@18/bin"

// cluster is a Postgres of the benchmark's own, which a shell stops and
// removes if this process goes.
type cluster struct {
	dir  string
	stop func()
}

// run runs a program, and fails the benchmark if it does not work.
func run(b *testing.B, name string, args ...string) string {
	b.Helper()
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		b.Fatalf("%s %v: %v: %s", name, args, err, out)
	}
	return string(out)
}

// reaper stops a cluster and removes it once its input closes.
const reaper = `trap "" INT TERM HUP
cat >/dev/null
"$0" -D "$1/data" -m immediate -w stop >/dev/null 2>&1
rm -rf "$1"`

// clustered lays out a cluster, not yet started.
func clustered(b *testing.B) *cluster {
	b.Helper()
	dir, err := os.MkdirTemp("/tmp", "kfp")
	if err != nil {
		b.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", reaper,
		filepath.Join(pgbin, "pg_ctl"), dir)
	in, err := cmd.StdinPipe()
	if err != nil || cmd.Start() != nil {
		b.Fatal("no reaper", err)
	}
	run(b, filepath.Join(pgbin, "initdb"), "-D",
		filepath.Join(dir, "data"), "-U", "karl", "-A", "trust",
		"-E", "UTF8", "--locale=C", "--no-sync")
	return &cluster{dir: dir, stop: func() {
		_ = in.Close()
		_ = cmd.Wait()
	}}
}

// start starts the cluster, stopped first if it runs, with the settings.
func (c *cluster) start(b *testing.B, settings string) {
	b.Helper()
	options := "-c listen_addresses='' -k " + c.dir
	for _, one := range strings.Split(settings, ";") {
		if one != "" {
			options += " -c " + one
		}
	}
	run(b, filepath.Join(pgbin, "pg_ctl"), "-D",
		filepath.Join(c.dir, "data"), "-w", "-m", "fast", "-l",
		filepath.Join(c.dir, "log"), "-o", options, "restart")
}

// url is the address of the cluster's one database.
func (c *cluster) url() string {
	return "postgres://karl@/postgres?sslmode=disable&host=" + c.dir
}

// pids are the cluster's processes.
func (c *cluster) pids() []string {
	head, err := os.ReadFile(filepath.Join(c.dir, "data",
		"postmaster.pid"))
	if err != nil {
		return nil
	}
	first, _, _ := strings.Cut(string(head), "\n")
	out, _ := exec.Command("pgrep", "-P", first).Output()
	return append(strings.Fields(string(out)), first)
}

// filled puts a made history in the store, its text of real size.
func filled(b *testing.B, url string, events int, seed uint64) {
	b.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, url)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	dress, seen := recall.Dressing(seed), map[string]bool{}
	plan := generate.Plan{Seed: seed, Sessions: max(48, events/500),
		Events: events}
	for source, err := range generate.New(plan).Sources() {
		if err != nil {
			b.Fatal(err)
		}
		var items []stream.Item
		for item, err := range source.Items {
			if err != nil {
				b.Fatal(err)
			}
			if !seen[item.Key] {
				seen[item.Key] = true
				dress(item.Event)
			}
			items = append(items, item)
		}
		if _, err := s.Put(ctx, source.Session, items); err != nil {
			b.Fatal(err)
		}
	}
}

// used is what a set of processes holds, in bytes: private memory, the most
// it has been, and pages of files it has mapped and resident.
type used struct{ now, peak, mapped int64 }

// bytesIn is the number of bytes after a label in footprint's output.
func bytesIn(out, label string) int64 {
	_, after, found := strings.Cut(out, label)
	if !found {
		return 0
	}
	n, _ := strconv.ParseInt(strings.Fields(after)[0], 10, 64)
	return n
}

// measured asks footprint what the processes hold together, with memory
// they share counted once.
func measured(pids ...string) used {
	out, err := exec.Command("footprint",
		append([]string{"-f", "bytes"}, pids...)...).Output()
	if err != nil {
		return used{}
	}
	text := string(out)
	got := used{now: bytesIn(text, "phys_footprint:"),
		peak: bytesIn(text, "phys_footprint_peak:")}
	if sum := bytesIn(text, "Summary Footprint:"); sum > 0 {
		got.now, got.peak = sum, sum
	}
	// A row is dirty, clean, reclaimable, regions, then its name.
	for _, row := range strings.Split(text, "\n") {
		f := strings.Fields(row)
		if len(f) > 4 && strings.HasSuffix(row, "mapped file") {
			n, _ := strconv.ParseInt(f[2], 10, 64)
			got.mapped += n
		}
	}
	return got
}

// watched is karl and its database while something is done: the most each
// held, and the most both did at once.
type watched struct{ karl, pg, both int64 }

// watch samples both until the function returned is called.
func watch(karl string, c *cluster) func() watched {
	var most watched
	var waiting sync.WaitGroup
	done := make(chan struct{})
	waiting.Go(func() {
		for {
			k, p := measured(karl), measured(c.pids()...)
			most.karl = max(most.karl, k.now, k.peak)
			most.pg = max(most.pg, p.now)
			most.both = max(most.both, max(k.now, k.peak)+p.now)
			select {
			case <-done:
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	})
	return func() watched {
		close(done)
		waiting.Wait()
		return most
	}
}

// service is a running karl.
type service struct {
	cmd    *exec.Cmd
	client *serve.Client
}

// pid is the process, as footprint is told it.
func (s service) pid() string { return strconv.Itoa(s.cmd.Process.Pid) }

// home makes a home whose config runs karl on the database, with nothing to
// collect, and gives karl's folder.
func home(b *testing.B, url string) (at, dir string) {
	b.Helper()
	at, empty := b.TempDir(), b.TempDir()
	dir, err := os.MkdirTemp("/tmp", "kfd")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = os.RemoveAll(dir) })
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	config := filepath.Join(at, ".config", "karl")
	text := fmt.Sprintf("dir %s\ndatabase %s\nport %d\n"+
		"min-free-gb 1\narchive made-up %s\n", dir, url, port, empty)
	err = os.MkdirAll(config, 0o700)
	if err == nil {
		err = os.WriteFile(filepath.Join(config, "config"),
			[]byte(text), 0o600)
	}
	if err != nil {
		b.Fatal(err)
	}
	return at, dir
}

// served starts karl from a home, and stops it when the benchmark ends.
func served(b *testing.B, exe, at, dir string) service {
	b.Helper()
	cmd := exec.Command(exe, "serve")
	cmd.Env = append(os.Environ(), "HOME="+at, "GOMAXPROCS=2")
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		b.Fatal(err)
	}
	s := service{cmd, serve.NewClient(dir)}
	b.Cleanup(func() { s.stopped() })
	return s
}

// stopped ends the service and waits for it.
func (s service) stopped() {
	if s.cmd.ProcessState == nil {
		_ = s.cmd.Process.Signal(syscall.SIGTERM)
		_ = s.cmd.Wait()
	}
}

// current waits until karl says it is up to date, and says how long.
func (s service) current(b *testing.B) time.Duration {
	b.Helper()
	start := time.Now()
	for time.Since(start) < 20*time.Minute {
		got, err := s.client.Status(context.Background())
		if err == nil && !got.Current.IsZero() && got.Doing == "waiting" {
			return time.Since(start)
		}
		time.Sleep(100 * time.Millisecond)
	}
	b.Fatal("karl never caught up")
	return 0
}

// questions are what is asked of karl: a word in most events, a rare one, a
// phrase, the latest, a person's latest and who touched a file.
func questions() []string {
	word := recall.CommonWord(1)
	return []string{
		`{"find":"` + word + `"}`,
		`{"find":"walrus ` + word + `"}`,
		`{"find":"\"` + word + " " + word + `\""}`,
		`{}`, `{"by":"person"}`, `{"file":"kettle.txt"}`,
		`{"find":"` + word + `","all":true}`,
	}
}

// asked asks each question, then all of them at once, and gives the
// longest any took alone.
func (s service) asked(b *testing.B) (longest time.Duration) {
	b.Helper()
	ctx := context.Background()
	for _, q := range questions() {
		start := time.Now()
		if _, err := s.client.Ask(ctx, []byte(q)); err != nil {
			b.Fatal(err)
		}
		longest = max(longest, time.Since(start))
	}
	var waiting sync.WaitGroup
	for _, q := range questions() {
		waiting.Go(func() {
			if _, err := s.client.Ask(ctx, []byte(q)); err != nil {
				b.Error(err)
			}
		})
	}
	waiting.Wait()
	return longest
}

// mb writes bytes as megabytes.
func mb(n int64) string { return fmt.Sprintf("%.0f MB", float64(n)/1e6) }

// footprinted loads a history of a size, has karl follow it for the first
// time, restarts karl, lets it rest, asks it, and adds to the history.
func footprinted(b *testing.B, exe string, events int) {
	b.Helper()
	c := clustered(b)
	defer c.stop()
	c.start(b, *pgset)
	filled(b, c.url(), events, 1)
	run(b, filepath.Join(pgbin, "vacuumdb"), "-h", c.dir, "-U", "karl",
		"--analyze", "postgres")
	c.start(b, *pgset)
	at, dir := home(b, c.url()+"&"+*pool)
	first := served(b, exe, at, dir)
	done := watch(first.pid(), c)
	took := first.current(b)
	load := done()
	first.stopped()
	b.Logf("%d events, first load %v: karl %s + postgres %s, together "+
		"%s", events, took, mb(load.karl), mb(load.pg), mb(load.both))
	rested(b, c, served(b, exe, at, dir), events)
}

// rested measures a karl that has its index: at rest, asked and following.
func rested(b *testing.B, c *cluster, s service, events int) {
	b.Helper()
	defer s.stopped()
	opened := s.current(b)
	time.Sleep(3 * time.Second)
	k, p := measured(s.pid()), measured(c.pids()...)
	b.Logf("  at rest (ready in %v): karl %s + postgres %s, together "+
		"%s; mapped file pages resident %s", opened, mb(k.now),
		mb(p.now), mb(k.now+p.now), mb(k.mapped))
	done := watch(s.pid(), c)
	longest := s.asked(b)
	most := done()
	b.Logf("  answering (slowest alone %v): karl %s + postgres %s, "+
		"together %s; mapped %s", longest, mb(most.karl), mb(most.pg),
		mb(most.both), mb(measured(s.pid()).mapped))
	// Watched only once the putting, which is not karl's, is done.
	filled(b, c.url(), 2000, uint64(events))
	done = watch(s.pid(), c)
	time.Sleep(35 * time.Second)
	most = done()
	b.Logf("  following 2,000 more: karl %s + postgres %s, together %s",
		mb(most.karl), mb(most.pg), mb(most.both))
	maintained(b, c, s)
}

// maintained measures the database at its worst upkeep: a vacuum and
// analyze of everything and the building of an index, while karl rests.
// It also says how much the database is on disk, which the system may hold
// in its file cache.
func maintained(b *testing.B, c *cluster, s service) {
	b.Helper()
	done := watch(s.pid(), c)
	run(b, filepath.Join(pgbin, "psql"), "-h", c.dir, "-U", "karl",
		"-d", "postgres", "-qc", "VACUUM (ANALYZE)", "-c",
		"CREATE INDEX kfp ON events (kind, role, at)", "-c",
		"DROP INDEX kfp")
	most := done()
	size := run(b, "du", "-sk", filepath.Join(c.dir, "data", "base"))
	kb, _ := strconv.ParseInt(strings.Fields(size)[0], 10, 64)
	b.Logf("  vacuum, analyze and an index: postgres %s; database files "+
		"%s", mb(most.pg), mb(kb*1024))
}

// BenchmarkFootprint measures what karl and its Postgres hold together at
// several sizes. Run it with -benchtime=1x -v.
//
//	tests: serve.Server, Recall.Follow, Recall.Find
//	behaviour: reports the private memory of karl and of its database
//	ft:id=karl.recall.footprint.together
//	ft:role=performance
//	ft:inputs=seeded-rng:1
//	ft:constraints=postgres;darwin;short-gated
//	ft:objective=compactness
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkFootprint(b *testing.B) {
	if testing.Short() {
		b.Skip("large")
	}
	exe := filepath.Join(b.TempDir(), "karl")
	run(b, "go", "build", "-o", exe, "../cmd/karl")
	for b.Loop() {
		for _, one := range strings.Split(*footprint, ",") {
			events, err := strconv.Atoi(strings.TrimSpace(one))
			if err != nil || events <= 0 {
				b.Fatalf("-footprint %q", *footprint)
			}
			footprinted(b, exe, events)
		}
	}
}
