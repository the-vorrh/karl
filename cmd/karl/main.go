// Command karl keeps what agents here said and did, and answers about it.
//
//	karl start            run the service in the background
//	karl find WORDS...    ask it
//	karl mcp              what a harness starts, to ask it as a tool
//
// One service holds the index and follows the sources. Everything else is a
// client of its socket, in karl's folder. Every verb, flag and setting is
// puzzlemouth's.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/the-vorrh/karl/internal/client"
	"github.com/the-vorrh/karl/internal/meter"
	"github.com/the-vorrh/karl/serve"
)

// build, built, who and sids are stamped by game as it builds.
var build, built, who, sids string

// closing bounds writing the last of what was measured.
const closing = 5 * time.Second

// main runs the command line and leaves with how it went.
func main() {
	os.Exit(run(os.Args[1:]))
}

// run runs one command line and says how it went.
func run(args []string) int {
	// A config that cannot be read is refused by the verb, which reads
	// it again and says where it is wrong.
	set, _ := readSettings(nil)
	w := newWorld(set, dial)
	code := w.tool().Run(args, os.Stdout, os.Stderr)
	// The service's measuring is closed only now, after its scope is.
	ctx, cancel := context.WithTimeout(context.Background(), closing)
	defer cancel()
	if err := w.meter.Close(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "karl:", err)
		return max(code, 1)
	}
	return code
}

// dial is a client of the karl whose folder is dir.
func dial(dir, harness string) client.Karl {
	// For a harness that does not say the session, the directory says whose
	// home it is.
	at, _ := os.Getwd()
	return serve.NewClient(dir).As(harness).
		From(running(), at)
}

// newWorld is what a tool is built from.
func newWorld(set settings, d client.Dial) *world {
	return &world{set: set, dial: d, open: openStore, errs: os.Stderr,
		vault: openVault, wakes: openWaking, session: running(),
		meter: meter.New(set.Database, time.Now)}
}

// running is the session karl is run in, or empty. Claude Code tells what
// it starts which that is.
func running() string { return os.Getenv("CLAUDE_CODE_SESSION_ID") }
