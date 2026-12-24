package harness

// Running a harness as a program, which both of them are.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// patience is the longest one run may take.
const patience = 5 * time.Minute

// Setup is what every run is given.
type Setup struct {
	// Karl is the built karl, and Dir the folder of the one serving.
	Karl, Dir string
	// Skill is the skill's file, or empty to run without it.
	Skill string
	// Keep is the folder that transcripts are kept in.
	Keep string
}

// kept is the path of one of a run's files.
func (s Setup) kept(a Ask, harness, end string) string {
	return filepath.Join(s.Keep, a.ID+"-"+harness+end)
}

// without is the environment less what names a harness that started this
// one, so that a run is not taken for part of it.
func without(env []string, prefixes ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(v string) bool {
		if strings.HasPrefix(v, "CLAUDE_CONFIG_DIR=") {
			return false
		}
		return slices.ContainsFunc(prefixes, func(p string) bool {
			return strings.HasPrefix(v, p)
		})
	})
}

// program is one command to run for one question.
type program struct {
	bin, dir string
	args     []string
	env      []string
}

// run runs it, keeps what it wrote beside the question's name, and returns
// what it wrote and how long it took.
func (p program) run(
	ctx context.Context, s Setup, a Ask, harness string,
) (out []byte, took time.Duration, failed error) {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	// #nosec G204 -- the harness program the trial is set to run
	cmd := exec.CommandContext(ctx, p.bin, p.args...)
	cmd.Dir, cmd.Env = p.dir, p.env
	var said, complained strings.Builder
	cmd.Stdout, cmd.Stderr = &said, &complained
	// What it leaves running must not keep the run open.
	cmd.WaitDelay = 5 * time.Second
	began := time.Now()
	err := cmd.Run()
	took = time.Since(began)
	out = []byte(said.String())
	if err != nil {
		text := strings.TrimSpace(complained.String())
		err = fmt.Errorf("%w: %.200s", err, text)
	}
	keep := errors.Join(
		os.WriteFile(s.kept(a, harness, ".jsonl"), out, 0o600),
		os.WriteFile(s.kept(a, harness, ".err"),
			[]byte(complained.String()), 0o600))
	return out, took, errors.Join(err, keep)
}

// scratch makes an empty folder to work in, whose path has no dot in it,
// and returns what removes it.
func scratch() (string, func(), error) {
	dir, err := os.MkdirTemp("/tmp", "karlask")
	if err != nil {
		return "", nil, err
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}

// place writes a file and the folders above it.
func place(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// #nosec G703 -- a file in a folder the trial made or was given
	return os.WriteFile(path, body, 0o600)
}

// lines are the lines of an output that look like JSON objects.
func lines(out []byte) []string {
	var all []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "{") {
			all = append(all, line)
		}
	}
	return all
}
