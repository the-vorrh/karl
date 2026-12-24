package harness

// Codex, run as `codex exec` with the karl server given by settings on the
// command line. Its home for the run is a folder of its own, which holds
// its login and nothing else: it keeps no session and reads no config.
//
// It is given no shell, which could read anything of anyone's. Codex reads
// a skill with one, so the skill's words go where it loads them whole, in
// the AGENTS.md of the folder it works in.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Codex runs Codex.
type Codex struct {
	Setup
	// Bin is the codex program, and Model the model, or empty for Codex's
	// own choice.
	Bin, Model string
	// Home is the CODEX_HOME that has been logged in for this.
	Home string
}

// Name is codex.
func (c Codex) Name() string { return "codex" }

// apiKey is the setting by which Codex takes a key in place of a login.
// #nosec G101 -- the name of a variable, and no key
const apiKey = "CODEX_API_KEY"

// LoggedIn says what is needed when there is no key and no login.
func (c Codex) LoggedIn(ctx context.Context) error {
	if os.Getenv(apiKey) != "" {
		return nil
	}
	if c.Home == "" {
		const need = "codex needs %s, or a home of its own: run " +
			"`CODEX_HOME=DIR codex login` once, then give -codex-home DIR"
		return fmt.Errorf(need, apiKey)
	}
	// #nosec G204 -- the codex program the trial is set to run
	cmd := exec.CommandContext(ctx, c.Bin, "login", "status")
	cmd.Env = c.env(c.Home)
	out, err := cmd.CombinedOutput()
	if err != nil || strings.Contains(string(out), "Not logged in") {
		return fmt.Errorf("codex is not logged in there: run "+
			"`CODEX_HOME=%s codex login`", c.Home)
	}
	return nil
}

// env gives codex a home directory with no skills of anyone's in it, and
// for its own home the one logged in, or with a key a throwaway one.
func (c Codex) env(home string) []string {
	own := cmp.Or(c.Home, filepath.Join(home, ".codex"))
	env := append(without(os.Environ(), "CODEX", "CLAUDE", "HOME="),
		"CODEX_HOME="+own, "HOME="+home)
	if key := os.Getenv(apiKey); key != "" {
		env = append(env, apiKey+"="+key)
	}
	return env
}

// Run asks it once. It reports no cost, so limit cannot bound it.
func (c Codex) Run(ctx context.Context, a Ask, _ float64) Transcript {
	dir, gone, err := scratch()
	if err != nil {
		return Transcript{Failed: err.Error()}
	}
	defer gone()
	p, err := c.program(dir, a)
	if err != nil {
		return Transcript{Failed: err.Error()}
	}
	out, took, err := p.run(ctx, c.Setup, a, c.Name())
	t := readCodex(out)
	t.Took = took
	if err != nil && t.Failed == "" && t.Reply == "" {
		t.Failed = err.Error()
	}
	return t
}

// settings are what adds karl's server for one run.
func (c Codex) settings() []string {
	args := strings.Join([]string{strconv.Quote("mcp"),
		strconv.Quote("--dir"), strconv.Quote(c.Dir)}, ",")
	const server = "mcp_servers.karl."
	return []string{
		"-c", server + "command=" + strconv.Quote(c.Karl),
		"-c", server + "args=[" + args + "]",
		"-c", server + `default_tools_approval_mode="approve"`,
	}
}

// off are the features a run is not given: those that run commands or
// reach the machine.
var off = []string{
	"shell_tool", "unified_exec", "computer_use", "browser_use", "apps"}

// program is the command for a question.
func (c Codex) program(dir string, a Ask) (program, error) {
	work := filepath.Join(dir, "work")
	// A throwaway home must be there before codex is.
	own := os.MkdirAll(filepath.Join(dir, ".codex"), 0o700)
	if err := errors.Join(own, os.MkdirAll(work, 0o700)); err != nil {
		return program{}, err
	}
	if c.Skill != "" {
		body, err := os.ReadFile(c.Skill)
		at := filepath.Join(work, "AGENTS.md")
		if err := errors.Join(err, place(at, body)); err != nil {
			return program{}, err
		}
	}
	args := []string{"exec", "--json", "--ephemeral",
		"--ignore-user-config", "--ignore-rules",
		"--skip-git-repo-check", "-s", "read-only", "-C", work}
	for _, feature := range off {
		args = append(args, "--disable", feature)
	}
	if c.Model != "" {
		args = append(args, "-m", c.Model)
	}
	args = append(append(args, c.settings()...), a.Words)
	return program{c.Bin, work, args, c.env(dir)}, nil
}

// codexLine is what matters of one line of `codex exec --json`.
type codexLine struct {
	Type string `json:"type"`
	Item struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Server string `json:"server"`
		// Arguments and Result are a call to a server's tool.
		Arguments json.RawMessage `json:"arguments"`
		Result    struct {
			Content json.RawMessage `json:"content"`
		} `json:"result"`
		Error *struct{ Message string } `json:"error"`
	} `json:"item"`
	// Message and Error say what went wrong.
	Message string                    `json:"message"`
	Error   *struct{ Message string } `json:"error"`
}

// readCodex reads a run's JSON lines. The answer is the last thing the
// agent said.
func readCodex(out []byte) Transcript {
	var t Transcript
	done, why := false, ""
	for _, line := range lines(out) {
		var l codexLine
		if json.Unmarshal([]byte(line), &l) != nil {
			continue
		}
		switch l.Type {
		case "item.completed":
			t.item(l)
		case "turn.completed":
			done = true
		case "turn.failed":
			if l.Error != nil {
				why = l.Error.Message
			}
		case "error":
			why = l.Message
		}
	}
	if !done {
		t.Failed = fmt.Sprintf("the turn did not finish: %.200s", why)
	}
	return t
}

// item takes something the agent did.
func (t *Transcript) item(l codexLine) {
	switch {
	case l.Item.Type == "agent_message":
		t.Reply = l.Item.Text
	case l.Item.Type == "mcp_tool_call" && l.Item.Server == "karl":
		given := textOf(l.Item.Result.Content)
		if l.Item.Error != nil {
			given += l.Item.Error.Message
		}
		asked := string(l.Item.Arguments)
		t.Calls = append(t.Calls, Call{Asked: asked, Given: len(given)})
	}
}
