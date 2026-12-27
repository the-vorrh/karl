// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package sessions

import (
	"testing"

	"github.com/the-vorrh/vulture"
	"github.com/the-vorrh/vulture/agy"
	"github.com/the-vorrh/vulture/crush"
	google "github.com/the-vorrh/vulture/gemini"
	"github.com/the-vorrh/vulture/generate"
	"github.com/the-vorrh/vulture/generate/database"
	wrote "github.com/the-vorrh/vulture/generate/gemini"
	"github.com/the-vorrh/vulture/opencode"
)

// The calls the database sessions make.
var (
	picture = database.Call{Tool: "Read", Pictured: true}
	failing = database.Call{Tool: "Bash", Outcome: database.Failed}
)

// steps is a session with each kind of thing a database harness records.
var steps = []database.Step{
	{Typed: true}, {Picture: true}, {Injected: true}, {Shell: true},
	{Reply: &database.Reply{Reasoning: true,
		Calls: []database.Call{failing}}},
	{Reply: &database.Reply{Calls: []database.Call{picture}}},
	{Refusal: true},
	{Compaction: &database.Compaction{Summary: true}},
	{Typed: true},
	{Compaction: &database.Compaction{}},
	{Typed: true},
}

// written is a generated session in one of the harnesses that keep no
// transcript of lines.
type written func(t *testing.T,
	told database.Scenario) (vulture.Home, string)

// harnesses are their generators.
var harnesses = map[string]written{
	"crush": inCrush, "opencode": inOpencode, "gemini": inGemini,
	"agy": inAgy,
}

// inCrush writes a crush database.
func inCrush(t *testing.T,
	told database.Scenario) (vulture.Home, string) {
	made, err := database.Crush(t.TempDir(), told, database.Odd{Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	return crush.At(made.Path), made.Session
}

// inOpencode writes an opencode database.
func inOpencode(t *testing.T,
	told database.Scenario) (vulture.Home, string) {
	made, err := database.Opencode(t.TempDir(), told,
		database.Odd{Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	return opencode.At(made.Path), made.Session
}

// inGemini writes a Gemini home.
func inGemini(t *testing.T,
	told database.Scenario) (vulture.Home, string) {
	made, err := wrote.Write(t.TempDir(), told, wrote.Odd{Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	return google.At(made.Home), made.Session
}

// inAgy writes an agy data directory.
func inAgy(t *testing.T,
	told database.Scenario) (vulture.Home, string) {
	dir := t.TempDir()
	made, err := database.Agy(dir, told, database.AgyOdd{})
	if err != nil {
		t.Fatal(err)
	}
	return agy.At(dir), made.Session
}

// generatedHome writes a session and opens it.
func generatedHome(t *testing.T, write written,
	told []database.Step) listed {
	t.Helper()
	home, id := write(t, database.Scenario{Steps: told})
	library, err := vulture.OpenHomes(home)
	if err != nil {
		t.Fatal(err)
	}
	return find(t, library, id)
}

// subagents adds Claude Code subagents listed under their session, which
// vulture describes from where their files are.
func subagents(t *testing.T, into map[string]listed) {
	t.Helper()
	library, err := generate.OverSubagents(t, sessionID, "tools")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{generate.ChildAgent, generate.NestedAgent,
		generate.WorkflowAgent, generate.BareAgent} {
		into["claude "+id] = find(t, library, id)
	}
}

// everySession is a generated session of every harness and form, by name.
func everySession(t *testing.T) map[string]listed {
	t.Helper()
	made := map[string]listed{}
	subagents(t, made)
	for name, write := range harnesses {
		made[name] = generatedHome(t, write, steps)
	}
	for _, form := range forms {
		label := "claude "
		if form.codex {
			label = "codex "
		}
		if form.legacy {
			label = "older codex "
		}
		for name, body := range bodies(t, form, sessionID) {
			made[label+name] = form.open(t, sessionID, body)
		}
	}
	return made
}
