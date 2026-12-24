// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package harness

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// claudeRun is a run as Claude Code writes one, made up by hand.
const claudeRun = `warning: a line that is not JSON
{"type":"system","subtype":"init","mcp_servers":[{"name":"karl",` +
	`"status":"connected"}]}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t0",` +
	`"name":"ToolSearch","input":{"query":"select:mcp__karl__karl"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result",` +
	`"tool_use_id":"t0","content":[{"type":"tool_reference"}]}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1",` +
	`"name":"mcp__karl__karl","input":{"find":"quokka"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result",` +
	`"tool_use_id":"t1","content":[{"type":"text","text":"12345"},` +
	`{"type":"text","text":"678"}]}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"so"},` +
	`{"type":"tool_use","id":"t2","name":"mcp__karl__karl","input":{}}]}}
{"type":"user","message":{"content":[{"type":"tool_result",` +
	`"tool_use_id":"t2","content":"ab"}]}}
{"type":"user","message":{"content":"a plain string"}}
{"type":"result","subtype":"success","is_error":false,` +
	`"result":"the answer","total_cost_usd":0.0125}
`

// TestClaudesOutputIsRead takes the calls, their bytes, the reply and the
// cost from a run.
//
//	tests: readClaude
//	behaviour: reads a run's calls of karl, bytes, reply and cost
//	ft:id=karl.trial.harness.claude_read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestClaudesOutputIsRead(t *testing.T) {
	t.Parallel()
	got := readClaude([]byte(claudeRun))
	want := []Call{{`{"find":"quokka"}`, 8}, {`{}`, 2}}
	if !slices.Equal(got.Calls, want) || got.Reply != "the answer" ||
		got.Cost != 0.0125 || !got.Priced || got.Failed != "" {
		t.Fatalf("got %+v", got)
	}
}

// TestClaudesFailuresAreSeen has runs that cannot be scored.
//
//	tests: readClaude
//	behaviour: fails a run that did not connect, finish or succeed
//	anti-test of: TestClaudesOutputIsRead
//	ft:id=karl.trial.harness.claude_failed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestClaudesFailuresAreSeen(t *testing.T) {
	t.Parallel()
	for want, out := range map[string]string{
		"the karl server is failed": `{"type":"system","mcp_servers":[` +
			`{"name":"karl","status":"failed"}]}` + "\n" +
			`{"type":"result","subtype":"success","result":"x"}`,
		"no result line": `{"type":"system"}` + "\n{not json}",
		"error_max_budget_usd": `{"type":"result","subtype":` +
			`"error_max_budget_usd","is_error":true}`,
	} {
		if got := readClaude([]byte(out)); !strings.Contains(
			got.Failed, want) {
			t.Errorf("%s: got %q", want, got.Failed)
		}
	}
}

// codexRun is a run as `codex exec --json` writes one, made up by hand.
const codexRun = `{"type":"thread.started","thread_id":"made-up"}
{"type":"turn.started"}
{"type":"item.completed","item":{"id":"0","type":"agent_message",` +
	`"text":"looking"}}
{"type":"item.started","item":{"id":"1","type":"mcp_tool_call",` +
	`"server":"karl","tool":"karl","arguments":{"find":"quokka"}}}
{"type":"item.completed","item":{"id":"1","type":"mcp_tool_call",` +
	`"server":"karl","tool":"karl","arguments":{"find":"quokka"},` +
	`"result":{"content":[{"type":"text","text":"12345678"}]},` +
	`"error":null,"status":"completed"}}
{"type":"item.completed","item":{"id":"2","type":"mcp_tool_call",` +
	`"server":"karl","tool":"karl","arguments":{},` +
	`"error":{"message":"no"},"status":"failed"}}
{"type":"item.completed","item":{"id":"3","type":"mcp_tool_call",` +
	`"server":"another","tool":"x","arguments":{}}}
{"type":"item.completed","item":{"id":"4","type":"agent_message",` +
	`"text":"the answer"}}
{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}
`

// TestCodexsOutputIsRead takes the calls of karl and the last thing said.
//
//	tests: readCodex
//	behaviour: reads karl's calls, their bytes and the last message
//	ft:id=karl.trial.harness.codex_read
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCodexsOutputIsRead(t *testing.T) {
	t.Parallel()
	got := readCodex([]byte(codexRun))
	want := []Call{{`{"find":"quokka"}`, 8}, {`{}`, 2}}
	if !slices.Equal(got.Calls, want) || got.Reply != "the answer" ||
		got.Priced || got.Failed != "" {
		t.Fatalf("got %+v", got)
	}
}

// TestCodexsFailuresAreSeen has turns that failed or never ended.
//
//	tests: readCodex
//	behaviour: fails a turn that did not finish, and says why
//	anti-test of: TestCodexsOutputIsRead
//	ft:id=karl.trial.harness.codex_failed
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCodexsFailuresAreSeen(t *testing.T) {
	t.Parallel()
	for want, out := range map[string]string{
		"refused": `{"type":"error","message":"refused"}` + "\n{bad}",
		"too long": `{"type":"turn.failed","error":` +
			`{"message":"too long"}}`,
		"did not finish": `{"type":"turn.started"}`,
	} {
		if got := readCodex([]byte(out)); !strings.Contains(
			got.Failed, want) {
			t.Errorf("%s: got %q", want, got.Failed)
		}
	}
}

// script writes a program that prints what a harness would.
func script(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "harness")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// printing is a script that prints a canned run.
func printing(t *testing.T, run string) string {
	return script(t, "cat <<'EOF'\n"+run+"\nEOF\n")
}

// setup is a setup with a skill and a folder to keep in.
func setup(t *testing.T) Setup {
	t.Helper()
	skill := filepath.Join(t.TempDir(), "SKILL.md")
	if err := os.WriteFile(skill, []byte("made up skill"), 0o600); err != nil {
		t.Fatal(err)
	}
	return Setup{Karl: "/made/karl", Dir: "/made/dir", Skill: skill,
		Keep: t.TempDir()}
}

// TestARunIsMadeAndKept runs each harness as a script.
//
//	tests: Claude.Run, Codex.Run, program.run
//	behaviour: runs the program, reads it and keeps what it wrote
//	ft:id=karl.trial.harness.run
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;child-process;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestARunIsMadeAndKept(t *testing.T) {
	t.Parallel()
	s, ask := setup(t), Ask{ID: "01-made", Words: "made up?"}
	harnesses := []Harness{
		Claude{Setup: s, Bin: printing(t, claudeRun), Model: "m"},
		Codex{Setup: s, Bin: printing(t, codexRun), Home: t.TempDir()},
	}
	for _, h := range harnesses {
		got := h.Run(context.Background(), ask, 0.1)
		if got.Failed != "" || got.Reply != "the answer" || got.Took <= 0 {
			t.Errorf("%s: %+v", h.Name(), got)
		}
		kept, err := os.ReadFile(s.kept(ask, h.Name(), ".jsonl"))
		if err != nil || !strings.Contains(string(kept), "the answer") {
			t.Errorf("%s kept %q, %v", h.Name(), kept, err)
		}
	}
}

// TestARunThatBreaksSaysHow has a program that fails, and none at all.
//
//	tests: Claude.Run, Codex.Run
//	behaviour: reports a harness that fails or is not there
//	anti-test of: TestARunIsMadeAndKept
//	ft:id=karl.trial.harness.run_fails
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic;child-process;temp-files
//	ft:objective=none
//	added: 2026-12-23
func TestARunThatBreaksSaysHow(t *testing.T) {
	t.Parallel()
	s, ask := setup(t), Ask{ID: "01-made"}
	gone := s
	gone.Skill = "/no/such/skill"
	bad := script(t, "echo broke >&2; exit 3")
	for want, h := range map[string]Harness{
		"no result line": Claude{Setup: s, Bin: bad},
		"did not finish": Codex{Setup: s, Bin: bad},
		"no such file":   Claude{Setup: gone, Bin: bad},
		"no/such/skill":  Codex{Setup: gone, Bin: bad},
	} {
		got := h.Run(context.Background(), ask, 0.1)
		if !strings.Contains(got.Failed, want) {
			t.Errorf("%s: got %q", want, got.Failed)
		}
	}
}
