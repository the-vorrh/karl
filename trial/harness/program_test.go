// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package harness

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// after is the argument that follows a flag, or empty.
func after(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// TestClaudeIsRunApart builds the command for one question, and looks at
// what it writes for it.
//
//	tests: Claude.program
//	behaviour: gives karl for one run, and reads no settings but the folder's
//	ft:id=karl.trial.harness.claude_command
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files;env
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestClaudeIsRunApart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "made-up")
	t.Setenv("CLAUDE_CONFIG_DIR", "/made/config")
	c := Claude{Setup: setup(t), Bin: "claude", Model: "haiku"}
	p, err := c.program(dir, Ask{Words: "why?"}, 0.25)
	if err != nil {
		t.Fatal(err)
	}
	for flag, want := range map[string]string{
		"-p": "why?", "--model": "haiku", "--setting-sources": "project",
		"--allowedTools":    "mcp__karl__karl,Skill",
		"--disallowedTools": denied,
		"--max-budget-usd":  "0.25", "--output-format": "stream-json",
		"--plugin-dir": filepath.Join(dir, "plugin"),
	} {
		if got := after(p.args, flag); got != want {
			t.Errorf("%s is %q", flag, got)
		}
	}
	env := strings.Join(p.env, "\n")
	if !slices.Contains(p.args, "--strict-mcp-config") ||
		!slices.Contains(p.args, "--no-session-persistence") ||
		strings.Contains(env, "SESSION_ID=made-up") ||
		!strings.Contains(env, "CLAUDE_CONFIG_DIR=/made/config") ||
		!strings.Contains(env, "DISABLE_AUTO_MEMORY=1") {
		t.Errorf("args %q", p.args)
	}
	wrote(t, after(p.args, "--mcp-config"), `"/made/karl"`, `"/made/dir"`)
	wrote(t, filepath.Join(dir, "plugin", "karl", "SKILL.md"), "made up")
}

// wrote checks that a file holds each part.
func wrote(t *testing.T, path string, parts ...string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		if !strings.Contains(string(body), part) {
			t.Errorf("%s lacks %q: %s", path, part, body)
		}
	}
}

// TestCodexIsRunApart builds the command for one question.
//
//	tests: Codex.program
//	behaviour: gives karl and the skill, no shell, in a home of its own
//	ft:id=karl.trial.harness.codex_command
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;temp-files;env
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestCodexIsRunApart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_API_KEY", "made-up-key")
	c := Codex{Setup: setup(t), Bin: "codex", Model: "m", Home: "/made/cx"}
	p, err := c.program(dir, Ask{Words: "why?"})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(p.args, " ")
	for _, want := range []string{"exec --json --ephemeral",
		"--ignore-user-config", "-s read-only", "-m m",
		`mcp_servers.karl.command="/made/karl"`,
		`mcp_servers.karl.args=["mcp","--dir","/made/dir"]`,
		"--disable shell_tool --disable unified_exec",
		`default_tools_approval_mode="approve"`} {
		if !strings.Contains(all, want) {
			t.Errorf("args lack %s: %s", want, all)
		}
	}
	env := strings.Join(p.env, "\n")
	if p.args[len(p.args)-1] != "why?" ||
		!strings.Contains(env, "CODEX_HOME=/made/cx") ||
		!strings.Contains(env, "HOME="+dir) ||
		!strings.Contains(env, "CODEX_API_KEY=made-up-key") {
		t.Errorf("env or question wrong: %s", all)
	}
	wrote(t, filepath.Join(dir, "work", "AGENTS.md"), "made up skill")
}

// TestCodexNeedsItsOwnWayIn checks for a key or a login before any run.
//
//	tests: Codex.LoggedIn
//	behaviour: refuses without a key or a login in a home of its own
//	ft:id=karl.trial.harness.codex_login
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;child-process;temp-files;env
//	ft:objective=none
//	ft:no-antitest=covered-in-table
//	added: 2026-12-23
func TestCodexNeedsItsOwnWayIn(t *testing.T) {
	ctx := context.Background()
	in := script(t, "echo Logged in using a made up account")
	out := script(t, "echo Not logged in; exit 1")
	t.Setenv("CODEX_API_KEY", "")
	for name, c := range map[string]struct {
		codex Codex
		ok    bool
	}{
		"no home": {Codex{Bin: in}, false},
		"logged":  {Codex{Bin: in, Home: t.TempDir()}, true},
		"not":     {Codex{Bin: out, Home: t.TempDir()}, false},
	} {
		if err := c.codex.LoggedIn(ctx); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	t.Setenv("CODEX_API_KEY", "made-up-key")
	if err := (Codex{Bin: out}).LoggedIn(ctx); err != nil {
		t.Errorf("with a key: %v", err)
	}
}

// TestThePluginIsWhole reads the plugin that a harness loads.
//
//	tests: skill/karl/SKILL.md
//	behaviour: the plugin names the skill and runs karl mcp
//	ft:id=karl.trial.harness.plugin
//	ft:role=correctness
//	ft:inputs=fixture:skill
//	ft:constraints=deterministic
//	ft:objective=none
//	ft:no-antitest=census
//	added: 2026-12-23
func TestThePluginIsWhole(t *testing.T) {
	t.Parallel()
	var manifest struct{ Name, Skills string }
	var servers struct {
		MCPServers map[string]struct {
			Command string
			Args    []string
		} `json:"mcpServers"`
	}
	for path, into := range map[string]any{
		"../../skill/.claude-plugin/plugin.json": &manifest,
		"../../skill/.mcp.json":                  &servers,
	} {
		body, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(body, into)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	karl := servers.MCPServers["karl"]
	if manifest.Name != "karl" || manifest.Skills != "./" ||
		karl.Command != "karl" || !slices.Equal(karl.Args, []string{"mcp"}) {
		t.Errorf("got %+v and %+v", manifest, servers)
	}
	wrote(t, "../../skill/karl/SKILL.md", "---\nname: karl\n",
		"Ask the karl tool")
}
