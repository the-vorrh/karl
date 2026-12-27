// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package harness

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/the-vorrh/karl/collect"
	"github.com/the-vorrh/karl/generate"
	"github.com/the-vorrh/karl/internal/answer"
	"github.com/the-vorrh/karl/internal/pgtest"
	"github.com/the-vorrh/karl/serve"
	"github.com/the-vorrh/karl/store"
)

// The flags of a trial. Nothing is run without -spend.
var (
	spend  = flag.Bool("spend", false, "run the trial, which costs money")
	which  = flag.String("harness", "claude", "claude or codex")
	model  = flag.String("model", "", "the model; haiku for claude")
	budget = flag.Float64("budget", 2, "dollars for the whole trial")
	most   = flag.Float64("cap", 0.25, "dollars for one run")
	atonce = flag.Int("atonce", 3, "runs at a time")
	kinds  = flag.String("kinds", "", "kinds of question, or all")
	each   = flag.Int("each", 1, "questions of each kind")
	bare   = flag.Bool("bare", false, "run without the skill")
	keep   = flag.String("keep", "", "folder for the transcripts")
	home   = flag.String("codex-home", "", "a CODEX_HOME logged in")
	until  = flag.String("until", "", "the day the history ends")
	seed   = flag.Uint64("seed", 1, "which made history")
	spread = flag.Int("sessions", 40, "sessions in the history")
	events = flag.Int("events", 4000, "events in the history")
)

// once keeps a second call of the benchmark from spending again.
var once sync.Once

// BenchmarkHarness runs a trial.
//
//	tests: Trial, Claude.Run, Codex.Run
//	behaviour: a real harness answers from karl, and each run is scored
//	ft:id=karl.trial.harness.bench
//	ft:role=correctness
//	ft:inputs=seeded-rng:flag
//	ft:constraints=env-gated;postgres;child-process;temp-files
//	ft:objective=none
//	ft:no-antitest=benchmark
//	added: 2026-12-23
func BenchmarkHarness(b *testing.B) {
	if !*spend {
		b.Skip("it spends money: give -spend to run it")
	}
	once.Do(func() { tried(b, os.Stdout) })
}

// tried builds karl and its world, runs the questions and writes how they
// went.
func tried(b *testing.B, out io.Writer) {
	setup := Setup{Keep: folder(b), Skill: skill(b)}
	h := chosen(b)
	made := history(b)
	asks, err := Questions(made, Pick{Each: *each, Kinds: named(*kinds)})
	if err != nil {
		b.Fatal(err)
	}
	setup.Karl, setup.Dir = built(b), served(b, made)
	h = with(h, setup)
	fmt.Fprintf(out, "%d runs with %s, at most %.2f dollars each, "+
		"stopping at %.2f. transcripts are kept in %s\n",
		len(asks), h.Name(), *most, *budget, setup.Keep)
	money := Budget{All: *budget, Each: *most, Atonce: *atonce}
	runs, spent := Trial(context.Background(), h, asks, money)
	var said strings.Builder
	Table(&said, runs, spent)
	ToRead(&said, runs)
	fmt.Fprint(out, "\n"+said.String())
	table := filepath.Join(setup.Keep, "table.txt")
	if err := os.WriteFile(table, []byte(said.String()), 0o600); err != nil {
		b.Fatal(err)
	}
}

// folder is where the transcripts go.
func folder(b *testing.B) string {
	dir := *keep
	if dir == "" {
		stamp := time.Now().Format("0102-150405")
		dir = filepath.Join("/tmp", "karl-trial-"+stamp)
	}
	whole, err := filepath.Abs(dir)
	if err == nil {
		err = os.MkdirAll(whole, 0o700)
	}
	if err != nil {
		b.Fatal(err)
	}
	return whole
}

// chosen is the harness asked for, checked before anything is made.
func chosen(b *testing.B) Harness {
	bin, err := exec.LookPath(*which)
	if err != nil {
		b.Fatal(err)
	}
	switch *which {
	case "claude":
		cheap := *model
		if cheap == "" {
			cheap = "haiku"
		}
		return Claude{Bin: bin, Model: cheap}
	case "codex":
		codex := Codex{Bin: bin, Model: *model, Home: *home}
		if err := codex.LoggedIn(context.Background()); err != nil {
			b.Fatal(err)
		}
		return codex
	}
	b.Fatalf("no harness %q: claude or codex", *which)
	return nil
}

// with gives the harness its setup.
func with(h Harness, setup Setup) Harness {
	switch h := h.(type) {
	case Claude:
		h.Setup = setup
		return h
	case Codex:
		h.Setup = setup
		return h
	}
	return h
}

// named splits a list of kinds.
func named(list string) []string {
	if list == "" || list == "all" {
		return nil
	}
	return strings.Split(list, ",")
}

// history is the made history, which ends on the day asked for, today if
// none, so that nothing in it is in a harness's future.
func history(b *testing.B) *generate.Made {
	end := time.Now().UTC().Truncate(24 * time.Hour)
	if *until != "" {
		var err error
		if end, err = time.Parse(time.DateOnly, *until); err != nil {
			b.Fatal(err)
		}
	}
	return generate.New(generate.Plan{Seed: *seed, To: end, Names: 6,
		Sessions: *spread, Events: *events})
}

// built builds karl.
func built(b *testing.B) string {
	bin := filepath.Join(b.TempDir(), "karl")
	cmd := exec.Command("go", "build", "-o", bin,
		"github.com/the-vorrh/karl/cmd/karl")
	if out, err := cmd.CombinedOutput(); err != nil {
		b.Fatalf("build karl: %v: %s", err, out)
	}
	return bin
}

// filled puts the history into a new database, on a server of its own.
func filled(b *testing.B, made *generate.Made) string {
	b.Cleanup(pgtest.Start())
	url := pgtest.Database(b)
	s, err := store.Open(context.Background(), url)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	report, err := collect.Run(context.Background(), s, made.Sources())
	if err != nil || len(report.Failures) > 0 {
		b.Fatal(err, report.Failures)
	}
	return url
}

// served serves the history until the benchmark ends, and returns the
// folder to ask in, once karl has been through everything.
func served(b *testing.B, made *generate.Made) string {
	url := filled(b, made)
	dir, err := os.MkdirTemp("/tmp", "kh")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = os.RemoveAll(dir) })
	server, err := serve.New(serve.Config{Dir: dir, Database: url,
		MinFree: 1, Answerer: answer.Answerer{Zone: time.UTC}})
	if err == nil {
		err = server.Start(context.Background())
	}
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = server.Stop(context.Background()) })
	for server.Status().Behind {
		time.Sleep(50 * time.Millisecond)
	}
	return dir
}

// skill is the repository's skill, or none for a run without it.
func skill(b *testing.B) string {
	if *bare {
		return ""
	}
	path, err := filepath.Abs("../../skill/karl/SKILL.md")
	if err == nil {
		_, err = os.Stat(path)
	}
	if err != nil {
		b.Fatal(err)
	}
	return path
}
