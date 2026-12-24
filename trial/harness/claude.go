package harness

// Claude Code, run as `claude -p` with the karl server given for the one
// run. Its settings and transcripts are left alone: it reads only the
// settings of the empty folder it works in, and keeps no session.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// claudeTool is the karl tool as Claude Code names it.
const claudeTool = "mcp__karl__karl"

// denied are the tools a run is not given. Claude Code runs a shell command
// that only reads without asking, which could read anything of anyone's.
// Subagents spend money of their own. The rest reach other sessions, the
// account or the files.
const denied = "Bash,PowerShell,Monitor,Task,Agent,Workflow," +
	"SendMessage,ListAgents,TaskStop,RemoteTrigger,PushNotification," +
	"CronCreate,CronDelete,CronList,ScheduleWakeup,SavePlugin," +
	"PublishPlugin,ShareOnboardingGuide,EnterWorktree,ExitWorktree," +
	"Write,Edit,NotebookEdit,WebFetch,WebSearch"

// Claude runs Claude Code.
type Claude struct {
	Setup
	// Bin is the claude program, and Model the model asked for.
	Bin, Model string
}

// Name is claude.
func (c Claude) Name() string { return "claude" }

// Run asks it once.
func (c Claude) Run(ctx context.Context, a Ask, limit float64) Transcript {
	dir, gone, err := scratch()
	if err != nil {
		return Transcript{Failed: err.Error()}
	}
	defer gone()
	p, err := c.program(dir, a, limit)
	if err != nil {
		return Transcript{Failed: err.Error()}
	}
	out, took, err := p.run(ctx, c.Setup, a, c.Name())
	t := readClaude(out)
	t.Took = took
	if err != nil && t.Failed == "" && t.Reply == "" {
		t.Failed = err.Error()
	}
	return t
}

// mcpConfig names the built karl as the server, over the folder.
func (c Claude) mcpConfig(dir string) (string, error) {
	type server struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"karl": server{c.Karl, []string{"mcp", "--dir", c.Dir}}}})
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "mcp.json")
	return path, place(path, config)
}

// manifest is the plugin's, with the skill beside it.
const manifest = `{"name":"karl","version":"0.0.1","skills":"./"}`

// plugin makes a plugin of the skill, and returns the flags that load it.
func (c Claude) plugin(dir string) ([]string, error) {
	if c.Skill == "" {
		return nil, nil
	}
	body, err := os.ReadFile(c.Skill)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(dir, "plugin")
	err = errors.Join(
		place(filepath.Join(root, "karl", "SKILL.md"), body),
		place(filepath.Join(root, ".claude-plugin", "plugin.json"),
			[]byte(manifest)))
	return []string{"--plugin-dir", root}, err
}

// program is the command for a question.
func (c Claude) program(
	dir string, a Ask, limit float64,
) (program, error) {
	config, err := c.mcpConfig(dir)
	if err != nil {
		return program{}, err
	}
	plugin, err := c.plugin(dir)
	if err != nil {
		return program{}, err
	}
	work := filepath.Join(dir, "work")
	args := append([]string{"-p", a.Words, "--model", c.Model,
		"--setting-sources", "project", "--strict-mcp-config",
		"--mcp-config", config, "--allowedTools", claudeTool + ",Skill",
		"--disallowedTools", denied,
		"--no-session-persistence", "--output-format", "stream-json",
		"--verbose", "--max-budget-usd",
		strconv.FormatFloat(limit, 'f', 2, 64)}, plugin...)
	env := append(without(os.Environ(), "CLAUDE"),
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1")
	return program{c.Bin, work, args, env}, os.MkdirAll(work, 0o700)
}

// claudeLine is what matters of one line of stream-json.
type claudeLine struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	// Servers are told by the first line.
	Servers []struct {
		Name, Status string
	} `json:"mcp_servers"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	// The rest are the last line's.
	Result  string  `json:"result"`
	Cost    float64 `json:"total_cost_usd"`
	IsError bool    `json:"is_error"`
}

// claudeBlock is one block of a message.
type claudeBlock struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
	// A tool's result names the use it answers.
	Use     string          `json:"tool_use_id"`
	Content json.RawMessage `json:"content"`
}

// readClaude reads a run's stream-json.
func readClaude(out []byte) Transcript {
	var t Transcript
	calls := map[string]int{}
	done := false
	for _, line := range lines(out) {
		var l claudeLine
		if json.Unmarshal([]byte(line), &l) != nil {
			continue
		}
		switch l.Type {
		case "system":
			t.note(l)
		case "assistant", "user":
			t.blocks(l.Message.Content, calls)
		case "result":
			done = true
			t.ended(l)
		}
	}
	if !done && t.Failed == "" {
		t.Failed = "no result line: the run did not finish"
	}
	return t
}

// note fails a run whose karl server did not connect.
func (t *Transcript) note(l claudeLine) {
	for _, s := range l.Servers {
		if s.Name == "karl" && s.Status != "connected" {
			t.Failed = "the karl server is " + s.Status
		}
	}
}

// ended takes the result line.
func (t *Transcript) ended(l claudeLine) {
	t.Reply, t.Cost, t.Priced = l.Result, l.Cost, true
	// Claude Code calls a run that could not log in a success.
	if l.IsError || l.Subtype != "success" {
		why := l.Subtype
		if l.Result != "" {
			why = l.Result
		}
		t.Failed = fmt.Sprintf("%.200s", why)
	}
}

// blocks takes the uses of karl and what came back from them. calls finds a
// call by the id of its use.
func (t *Transcript) blocks(content json.RawMessage, calls map[string]int) {
	var blocks []claudeBlock
	if json.Unmarshal(content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if b.Type == "tool_use" && b.Name == claudeTool {
			calls[b.ID] = len(t.Calls)
			t.Calls = append(t.Calls, Call{Asked: string(b.Input)})
		}
		if at, ok := calls[b.Use]; ok && b.Type == "tool_result" {
			t.Calls[at].Given += len(textOf(b.Content))
		}
	}
}

// textOf is the text of a result's content, which is a string or blocks.
func textOf(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var blocks []struct{ Text string }
	_ = json.Unmarshal(content, &blocks)
	var all strings.Builder
	for _, b := range blocks {
		all.WriteString(b.Text)
	}
	return all.String()
}
