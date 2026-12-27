// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"os"
	"testing"

	"github.com/the-vorrh/karl/internal/pgtest"
)

// TestRunSaysHowItWent runs command lines in a home with no config.
//
//	tests: run
//	behaviour: ends 0 for a line that works and 1 for one that cannot
//	ft:id=karl.cmd.run.codes
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=env;temp-files
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestRunSaysHowItWent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	quiet, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	out, errs := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = quiet, quiet
	defer func() {
		os.Stdout, os.Stderr = out, errs
		_ = quiet.Close()
	}()
	for line, want := range map[string]int{"--help": 0, "find": 1} {
		if got := run([]string{line}); got != want {
			t.Errorf("%s ended %d, want %d", line, got, want)
		}
	}
}

// TestTheVersionIsWhatWasStamped reads the version of a build stamped with
// a commit and of one that was not.
//
//	tests: version
//	behaviour: says the stamped commit, or that this is a development build
//	ft:id=karl.cmd.run.version
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=process-wide
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-23
func TestTheVersionIsWhatWasStamped(t *testing.T) {
	stamped := build
	defer func() { build = stamped }()
	build = ""
	unstamped := version()
	build = "made"
	if unstamped != "dev" || version() != "made" {
		t.Errorf("got %q and %q", unstamped, version())
	}
}

// TestTheStoreOpensOrSaysWhy opens a database that is there and one that is
// not.
//
//	tests: openStore
//	behaviour: gives a store to read and close, or the reason there is none
//	ft:id=karl.cmd.run.open_store
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;postgres
//	ft:objective=none
//	ft:no-antitest=both-cases-here
//	added: 2026-12-23
func TestTheStoreOpensOrSaysWhy(t *testing.T) {
	t.Parallel()
	<-serving
	held, done, err := openStore(t.Context(), pgtest.Fresh(t))
	if err != nil {
		t.Fatal(err)
	}
	all, err := held.Standing(t.Context())
	done()
	_, _, absent := openStore(t.Context(),
		"postgres://karl@/x?host=/nonexistent")
	if err != nil || len(all) != 0 || absent == nil {
		t.Errorf("got %v, %v, %v", all, err, absent)
	}
}
