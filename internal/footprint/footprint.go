// Package footprint measures what karl and its Postgres hold together, for
// benchmarks: a throwaway cluster of its own, and macOS's footprint over
// every process, with memory they share counted once.
package footprint

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// bin is where Postgres's programs are.
const bin = "/opt/homebrew/opt/postgresql@18/bin"

// reaper stops a cluster and removes it once its input closes, which also
// happens if this process goes.
const reaper = `trap "" INT TERM HUP
cat >/dev/null
"$0" -D "$1/data" -m immediate -w stop >/dev/null 2>&1
rm -rf "$1"`

// Cluster is a Postgres of a benchmark's own.
type Cluster struct {
	dir  string
	stop func()
}

// run runs a program, and says what it printed if it does not work.
func run(name string, args ...string) (string, error) {
	// #nosec G204 -- postgres programs from a fixed folder
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		base := filepath.Base(name)
		return "", fmt.Errorf("%s: %w: %s", base, err, out)
	}
	return string(out), nil
}

// Start makes a cluster and starts it with settings, each name=value, a
// semicolon between.
func Start(settings string) (*Cluster, error) {
	dir, err := os.MkdirTemp("/tmp", "kfc")
	if err != nil {
		return nil, err
	}
	c, err := reaped(dir)
	if err != nil {
		return nil, err
	}
	_, err = run(filepath.Join(bin, "initdb"), "-D", c.data(), "-U",
		"karl", "-A", "trust", "-E", "UTF8", "--locale=C", "--no-sync")
	if err == nil {
		err = c.boot(settings)
	}
	if err != nil {
		c.stop()
		return nil, err
	}
	return c, nil
}

// reaped is a cluster whose reaper waits.
func reaped(dir string) (*Cluster, error) {
	// #nosec G204 -- a fixed script, given our own paths as arguments
	cmd := exec.Command("/bin/sh", "-c", reaper,
		filepath.Join(bin, "pg_ctl"), dir)
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return nil, err
	}
	return &Cluster{dir: dir, stop: func() {
		_ = in.Close()
		_ = cmd.Wait()
	}}, nil
}

// data is the cluster's data directory.
func (c *Cluster) data() string { return filepath.Join(c.dir, "data") }

// boot starts the server.
func (c *Cluster) boot(settings string) error {
	options := "-c listen_addresses='' -k " + c.dir
	for _, one := range strings.Split(settings, ";") {
		if one != "" {
			options += " -c " + one
		}
	}
	_, err := run(filepath.Join(bin, "pg_ctl"), "-D", c.data(), "-w",
		"-l", filepath.Join(c.dir, "log"), "-o", options, "start")
	return err
}

// Stop stops the server and removes it.
func (c *Cluster) Stop() { c.stop() }

// URL is the address of the cluster's one database.
func (c *Cluster) URL() string {
	return "postgres://karl@/postgres?sslmode=disable&host=" + c.dir
}

// Query gives the one value a statement selects.
func (c *Cluster) Query(sql string) (string, error) {
	out, err := run(filepath.Join(bin, "psql"), "-h", c.dir, "-U", "karl",
		"-d", "postgres", "-Atc", sql)
	return strings.TrimSpace(out), err
}

// pids are the cluster's processes.
func (c *Cluster) pids() []string {
	head, err := os.ReadFile(filepath.Join(c.data(), "postmaster.pid"))
	if err != nil {
		return nil
	}
	first, _, _ := strings.Cut(string(head), "\n")
	// #nosec G204 -- the pid our own postgres wrote, as one argument
	out, _ := exec.Command("pgrep", "-P", first).Output()
	return append(strings.Fields(string(out)), first)
}

// used is what some processes hold, in bytes of private memory: now, and
// the most they have.
type used struct{ now, peak int64 }

// bytesIn is the number of bytes after a label in footprint's output.
func bytesIn(out, label string) int64 {
	_, after, found := strings.Cut(out, label)
	if !found {
		return 0
	}
	n, _ := strconv.ParseInt(strings.Fields(after)[0], 10, 64)
	return n
}

// measured asks footprint what the processes hold together.
func measured(pids ...string) used {
	// #nosec G204 -- footprint, given process ids as arguments
	out, err := exec.Command("footprint",
		append([]string{"-f", "bytes"}, pids...)...).Output()
	if err != nil {
		return used{}
	}
	text := string(out)
	got := used{now: bytesIn(text, "phys_footprint:"),
		peak: bytesIn(text, "phys_footprint_peak:")}
	if sum := bytesIn(text, "Summary Footprint:"); sum > 0 {
		got = used{sum, sum}
	}
	return got
}

// Held is karl and its database: what each held, and both at once, bytes.
type Held struct{ Karl, Postgres, Both int64 }

// String writes it in megabytes, as the goal is put.
func (h Held) String() string {
	const mb = 1e6
	return fmt.Sprintf("%.0f MB (karl %.0f, postgres %.0f)",
		float64(h.Both)/mb, float64(h.Karl)/mb, float64(h.Postgres)/mb)
}

// Now is what karl and the cluster hold now.
func (c *Cluster) Now(karl int) Held {
	k, p := measured(strconv.Itoa(karl)), measured(c.pids()...)
	return Held{Karl: k.now, Postgres: p.now, Both: k.now + p.now}
}

// look takes one sample of both, and keeps the most of each.
func (c *Cluster) look(karl int, most *Held) {
	k, p := measured(strconv.Itoa(karl)), measured(c.pids()...)
	most.Karl = max(most.Karl, k.now, k.peak)
	most.Postgres = max(most.Postgres, p.now)
	most.Both = max(most.Both, max(k.now, k.peak)+p.now)
}

// Watch samples both until the function returned is called, which gives
// the most each held and the most both did. Karl's is the most it has held
// since it started, so a spike between samples is not missed.
func (c *Cluster) Watch(karl int) func() Held {
	var most Held
	var waiting sync.WaitGroup
	done := make(chan struct{})
	waiting.Go(func() {
		// One more look is taken once it is called, however soon.
		for last := false; !last; {
			select {
			case <-done:
				last = true
			case <-time.After(200 * time.Millisecond):
			}
			c.look(karl, &most)
		}
	})
	return func() Held {
		close(done)
		waiting.Wait()
		return most
	}
}
