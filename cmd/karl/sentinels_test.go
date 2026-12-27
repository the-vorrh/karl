// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/vulture/generate"
)

// looked waits until karl has been through everything and its sentinels
// have looked, then gives what state wrote and how it ended.
func looked(t *testing.T, run runner, dir string) (string, int) {
	t.Helper()
	client := serve.NewClient(dir)
	await(t, "the sentinels to look", func() bool {
		status, err := client.Status(t.Context())
		return err == nil && !status.Current.IsZero() &&
			len(status.Sentinels.Losses) > 0
	})
	got := run(t.Context(), []string{"state", "--dir", dir}, "")
	return got.Output() + got.Errors(), got.Code()
}

// TestE2EAPlantedTypeFailsStateUntilKnown runs the built binary over a
// history with a line of a type no harness writes.
//
//	tests: main, state, readSettings, sentinel.Look
//	behaviour: state fails and names an unknown type until it is known
//	anti-test of: TestE2EAskedBothWays
//	ft:id=karl.cmd.e2e.sentinels
//	ft:role=correctness
//	ft:inputs=seeded-rng:1
//	ft:constraints=env-gated;postgres;temp-files;env;child-process
//	ft:objective=none
//	added: 2026-12-23
func TestE2EAPlantedTypeFailsStateUntilKnown(t *testing.T) {
	run, _ := fresh(t)
	<-serving
	home := t.TempDir()
	body, err := generate.Scenario("damaged", generate.Plain(1))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(home, "-made-up", "made-up.jsonl"), string(body))
	dir, _ := scratch(t)
	keyed(t, "home claude "+home)
	stop := started(t, run)
	said, code := looked(t, run, dir)
	stop()
	if code != 1 || !strings.Contains(said, "of unknown type no-such-type") ||
		strings.Contains(said, "missing:") {
		t.Fatalf("state ended %d saying %s", code, said)
	}
	at := filepath.Join(os.Getenv("HOME"), ".config", "karl", "config")
	config, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	put(t, at, string(config)+"known claude no-such-type\n")
	stop = started(t, run)
	defer stop()
	if said, code := looked(t, run, dir); code != 0 ||
		!strings.Contains(said, "not kept: claude unknown no-such-type") {
		t.Errorf("once known, state ended %d saying %s", code, said)
	}
}
