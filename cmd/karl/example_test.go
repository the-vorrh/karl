// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"fmt"
	"io"
	"testing/fstest"

	"github.com/the-vorrh/puzzlemouth/pzm"
)

// asked runs a command line with no config and no karl, and gives the exit
// status.
func asked(args ...string) int {
	in := pzm.NewInvocation(nil, io.Discard, io.Discard).
		WithConfig(fstest.MapFS{})
	return newWorld(defaults(), dial).tool().Invoke(args, in)
}

// Example_find asks a karl that is not running.
//
//	tests: verbs.find
//	behaviour: exits 1 when no karl answers
//	ft:id=karl.cmd.example.find
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_find() {
	fmt.Println(asked("find", "--dir", "/nowhere", "quokka"))
	// Output: 1
}

// Example_pull asks for one thing by its cite.
//
//	tests: verbs.pull
//	behaviour: exits 1 when no karl answers
//	ft:id=karl.cmd.example.pull
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_pull() {
	fmt.Println(asked("pull", "--dir", "/nowhere", "#1f2e"))
	// Output: 1
}

// Example_file asks for the calls that named a file.
//
//	tests: verbs.file
//	behaviour: exits 1 when no karl answers
//	ft:id=karl.cmd.example.file
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_file() {
	fmt.Println(asked("file", "--dir", "/nowhere", "cmd/main.go"))
	// Output: 1
}

// Example_state asks what karl is doing.
//
//	tests: verbs.state
//	behaviour: exits 1 when no karl answers
//	ft:id=karl.cmd.example.state
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_state() {
	fmt.Println(asked("state", "--dir", "/nowhere"))
	// Output: 1
}

// Example_slow asks what was slow.
//
//	tests: verbs.slow
//	behaviour: exits 1 when no karl answers
//	ft:id=karl.cmd.example.slow
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_slow() {
	fmt.Println(asked("slow", "--dir", "/nowhere", "--hours", "1"))
	// Output: 1
}

// Example_stats asks how this week went.
//
//	tests: verbs.stats
//	behaviour: exits 1 when no karl answers
//	ft:id=karl.cmd.example.stats
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_stats() {
	fmt.Println(asked("stats", "--dir", "/nowhere"))
	// Output: 1
}

// Example_mcp serves a harness that says nothing and goes.
//
//	tests: verbs.mcp
//	behaviour: ends well when the harness goes, with no karl
//	ft:id=karl.cmd.example.mcp
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=covered-by=TestMCPWithNoFolder
//	added: 2026-12-23
func Example_mcp() {
	fmt.Println(asked("mcp", "--dir", "/nowhere"))
	// Output: 0
}

// Example_export writes karl with no database named.
//
//	tests: verbs.export
//	behaviour: exits 1 when no database is set
//	ft:id=karl.cmd.example.export
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_export() {
	fmt.Println(asked("export", "--dry-run"))
	// Output: 1
}

// Example_update says what it would ask, and then asks with no karl there.
//
//	tests: verbs.update
//	behaviour: a dry run ends well, and a look with no karl ends with 1
//	ft:id=karl.cmd.example.update
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_update() {
	fmt.Println(asked("update", "--dir", "/nowhere", "--dry-run"))
	fmt.Println(asked("update", "--dir", "/nowhere"))
	// Output:
	// 0
	// 1
}

// Example_backup backs up with no database named. With one, and no
// backup-key, the file is not encrypted and the verb says so.
//
//	tests: keeping.backup
//	behaviour: exits 1 when no database is set
//	ft:id=karl.cmd.example.backup
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_backup() {
	fmt.Println(asked("backup", "--dry-run"))
	// Output: 1
}

// Example_restore restores with no database named. A file that is not
// encrypted is restored with no private key, and none is asked for.
//
//	tests: keeping.restore
//	behaviour: exits 1 when no database is set
//	ft:id=karl.cmd.example.restore
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-23
func Example_restore() {
	fmt.Println(asked("restore", "--dry-run"))
	// Output: 1
}

// Example_wake wakes with no database named, by hand and then as a hook,
// which ends well whatever is wrong.
//
//	tests: verbs.wake
//	behaviour: exits 1 with no database set, and 0 as a hook
//	ft:id=karl.cmd.example.wake
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-24
func Example_wake() {
	fmt.Println(asked("wake", "--dry-run"))
	fmt.Println(asked("wake", "--hook"))
	// Output:
	// 1
	// 0
}

// Example_journal asks what karl was asked, where it never was.
//
//	tests: verbs.journal
//	behaviour: needs no karl running, and says when nothing is written
//	ft:id=karl.cmd.example.journal
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-24
func Example_journal() {
	fmt.Println(asked("journal", "--dir", "/nowhere"))
	// Output: 0
}

// Example_mail asks for mail of a karl that is not running, by hand and then
// as a hook, which lets the agent stop.
//
//	tests: verbs.mail
//	behaviour: exits 1 when no karl answers, and 0 as a hook or dry run
//	ft:id=karl.cmd.example.mail
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=already-negative-case
//	added: 2026-12-26
func Example_mail() {
	fmt.Println(asked("mail", "ada", "--dir", "/nowhere"))
	fmt.Println(asked("mail", "--hook", "--dir", "/nowhere"))
	fmt.Println(asked("mail", "ada", "--take", "--dry-run"))
	// Output:
	// 1
	// 0
	// 0
}
