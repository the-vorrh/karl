// test-schema: github.com/slayer-engine/scrith/doc/test-schema.md#v1

package recall

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// records are the folders of the tables: an export and karl's own.
var records = []string{"/data/exports", "/data/karl"}

// sessions is where the tables' made home keeps its sessions.
const sessions = "/h/.claude/projects/p"

// isLookup judges a call made in a folder, as following does.
func isLookup(tool, input, folder string) bool {
	_, names := taken(call(tool, input))
	if names.dir != "" {
		folder = readFrom(folder, names.dir)
	}
	return names.looks && names.reads.in(folder, records)
}

// running is the input of a shell tool given a line.
func running(line string) string {
	b, err := json.Marshal(map[string]string{"command": line})
	if err != nil {
		panic(err)
	}
	return string(b)
}

// looks are lines, run by a shell in a folder of code, that only look into
// history.
var looks = []string{
	"grep -n harden /h/.claude/projects/p/s.jsonl",
	"grep -rn 'game harden' ~/.claude/projects | head -20",
	"rg -i harden /x/.codex/sessions --glob '*.jsonl' | wc -l",
	"cat /data/exports/a.json | jq -r '.[] | .title' | sort | uniq -c",
	"T=~/.claude/projects/p; grep -c harden $T/s.jsonl 2>/dev/null",
	"cd /data/exports && grep -l otter *.json; echo done",
	"cd ~/.claude && ls projects | tail -5",
	"sed -n '1,20p' /data/karl/README.md",
	"sed -n -e '/harden/p' -e '$=' /data/exports/a",
	"head -c 300 /h/.gemini/tmp/x/chats/c.json; printf '\\n'",
	"find /x/.codex/sessions -name '*.jsonl' -mtime -1 -print0",
	"wc -l ~/.local/share/opencode/log/*",
	"/usr/bin/grep -e harden -e lint /data/exports/a",
	"karl find game harden", "karl pull '#1f' --around 3",
	"karl file a.go; karl state && karl stats", "karl slow 2>&1",
	"karl find harden | grep -i ada | head",
	"grep -f /data/karl/words /data/exports/a",
	"cat $HOME/.claude/projects/p/a \"${HOME}/.codex/sessions/b\"",
}

// acts are lines that do something, or may, or read something else.
var acts = []string{
	"cat /h/.claude/projects/p/memory/MEMORY.md",
	"cat ~/.claude/projects/p/memory/a.md /data/exports/a",
	"HOME=/src; cat $HOME/.claude/notes",
	"grep -n harden main.go", "grep -rn harden .", "grep -rn harden",
	"rg harden", "find . -name '*.go'", "cat ~/notes/karl.md",
	"cat /data/karl-notes/a", "cat /data/exportsx/a",
	"cat /h/projects/.claude/x", "grep x /h/.claude/projects/../secret",
	"grep harden /data/exports/a && game push",
	"grep harden /data/exports/a; rm -rf build",
	"cat /data/exports/a | tee copy", "cat /data/exports/a > copy",
	"cat /data/exports/a | sh", "cat /data/exports/a | xargs rm",
	"cat /data/exports/a main.go", "cat $F", "cat $HOME/notes",
	"cat $(ls /data/exports)", "ls", "echo hello", "printf x",
	"ls /data/exports/a | sort -o out", "uniq /data/exports/a out",
	"find /data/exports -exec rm {} +", "find /data/exports -delete",
	"find /data/exports -fprint out", "find /data/exports -ok rm",
	"sed -i s/a/b/ /data/exports/a", "sed -n 'w out' /data/exports/a",
	"sed 's/a/b/w out' /data/exports/a", "sed '1e date' /data/exports/a",
	"sed 'r /etc/passwd' /data/exports/a",
	"sed -f script /data/exports/a", "rg --pre sh x /data/exports",
	"jq -f prog.jq /data/exports/a", "jq -L lib . /data/exports/a",
	"sort --output=o /data/exports/a", "sort -T /tmp -o o /data/exports/a",
	"grep --frob x /data/exports/a", "awk 1 /data/exports/a",
	"karl update", "karl backup --into f", "karl export --into f",
	"karl start", "karl", "cp /data/exports/a b", "printf -v T x",
	"cd /data/exports && grep x a; cd /src && grep x a",
	"cd /data/exports | cat a", "cd - && cat a",
	"X=1 ./grep x /data/exports/a", "sudo cat /data/exports/a",
	"cat <(curl x) /data/exports/a", "grep x /data/exports/a &",
}

// TestCallsThatOnlyLookIntoHistory judges the shell lines, and the calls of
// other tools, that are lookups.
//
//	tests: looking, reading.in
//	behaviour: karl's own, and a read or search of history alone, are
//	lookups
//	ft:id=karl.recall.lookup.is
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCallsThatOnlyLookIntoHistory(t *testing.T) {
	t.Parallel()
	for _, line := range looks {
		if !isLookup("Bash", running(line), "/src/code") {
			t.Error("not a lookup:", line)
		}
	}
	for _, c := range [][3]string{
		{"mcp__karl__karl", `{"find":"harden","lookups":true}`, ""},
		{"mcp__past__karl", `{}`, ""},
		{"karl", `{"pull":"#1"}`, ""},
		{"mcp_karl_karl", `{"file":"a.go"}`, ""},
		{"Read", `{"file_path":"/data/exports/a","limit":5}`, ""},
		{"Read", `{"file_path":"s.jsonl"}`, sessions},
		{"Grep", `{"pattern":"harden","path":"~/.claude/projects"}`, ""},
		{"Grep", `{"pattern":"harden"}`, sessions},
		{"Glob", `{"pattern":"/data/exports/**/*.json"}`, sessions},
		{"mcp__fs__read_file", `{"path":"/data/karl/x"}`, ""},
		{"read_many_files", `{"paths":["/data/exports/a"]}`, ""},
		{"find_by_name", `{"SearchDirectory":"/data/exports",` +
			`"Pattern":"*.json"}`, ""},
		{"shell", `{"command":["bash","-lc","cat s.jsonl"],` +
			`"workdir":"/h/.codex/sessions"}`, ""},
		{"exec_command", `{"cmd":"grep x s.jsonl"}`, sessions},
		{"shell", `{"command":["cat","/data/exports/a"]}`, ""},
		{"run_shell_command", `{"command":"cat c.json",` +
			`"directory":"/h/.gemini/tmp/x"}`, ""},
	} {
		if !isLookup(c[0], c[1], c[2]) {
			t.Error("not a lookup:", c)
		}
	}
}

// TestCallsThatActOrReadElsewhere judges what may not be left out.
//
//	tests: looking, reading.in
//	behaviour: an act, a reading of anything else, and any doubt, are not
//	lookups
//	anti-test of: TestCallsThatOnlyLookIntoHistory
//	ft:id=karl.recall.lookup.is_not
//	ft:role=correctness
//	ft:inputs=inline
//	ft:constraints=deterministic
//	ft:objective=none
//	added: 2026-12-23
func TestCallsThatActOrReadElsewhere(t *testing.T) {
	t.Parallel()
	for _, line := range acts {
		if isLookup("Bash", running(line), "/src/code") {
			t.Error("taken for a lookup:", line)
		}
	}
	for _, c := range [][3]string{
		{"Edit", `{"file_path":"/data/exports/a"}`, ""},
		{"Write", `{"file_path":"/data/exports/a","content":""}`, ""},
		{"Read", `{"file_path":"main.go"}`, "/src"},
		{"Read", `{"file_path":"s.jsonl"}`, ""},
		{"Read", `{"file_path":7}`, sessions},
		{"Read", `{}`, sessions},
		{"Grep", `{"pattern":"/data/exports"}`, "/src"},
		{"Grep", `{"pattern":"x","path":"/src/karl"}`, ""},
		{"Glob", `{"pattern":"**/*.jsonl"}`, "/src"},
		{"Bash", `{"description":"look"}`, sessions},
		{"mcp__karl__karl", `{"delete":true}`, ""},
		{"save_karl_notes", `{}`, ""},
		{"mcp__a__unkarl", `{}`, ""},
		{"TodoWrite", `{"command":"karl find x"}`, ""},
		{"Bash", `"karl find x"`, ""},
		{"Bash", `{"command":"karl find x`, ""},
		{"shell", `{"command":["rm","/data/exports/a"]}`, ""},
		{"shell", `{"command":[]}`, ""},
	} {
		if isLookup(c[0], c[1], c[2]) {
			t.Error("taken for a lookup:", c)
		}
	}
}

// TestAnyActMakesALineNoLookup puts a command outside what only reads
// before, after or in a pipe with lines that are lookups.
//
//	tests: lineReads, reads
//	behaviour: one command that is not known to only read unmakes a lookup
//	anti-test of: TestCallsThatOnlyLookIntoHistory
//	ft:id=karl.recall.lookup.any_act
//	ft:role=property
//	ft:inputs=seeded-rng:rapid
//	ft:constraints=property
//	ft:objective=none
//	added: 2026-12-23
func TestAnyActMakesALineNoLookup(t *testing.T) {
	t.Parallel()
	known := append([]string{"cd", "karl", "find", "echo", "printf"},
		"cat", "head", "tail", "wc", "ls", "cut", "tr", "uniq", "sort",
		"grep", "rg", "jq", "sed")
	rapid.Check(t, func(rt *rapid.T) {
		program := rapid.OneOf(
			rapid.SampledFrom([]string{
				"git", "rm", "tee", "mv", "curl",
				"sh", "xargs", "awk", "game", "kubectl", "python",
			}),
			rapid.StringMatching(`[a-z][a-z0-9_-]{0,8}`).Filter(
				func(s string) bool { return !slices.Contains(known, s) }),
		).Draw(rt, "program")
		act := strings.TrimSpace(program + " " +
			rapid.StringMatching(`[a-z0-9 ./-]{0,12}`).Draw(rt, "args"))
		line := rapid.SampledFrom(looks).Draw(rt, "line")
		joint := rapid.SampledFrom(
			[]string{"; ", " && ", " || ", " | ", "\n"}).Draw(rt, "joint")
		made := line + joint + act
		if rapid.Bool().Draw(rt, "first") {
			made = act + joint + line
		}
		if isLookup("Bash", running(made), "/src/code") {
			rt.Fatalf("%q was taken for a lookup", made)
		}
	})
}
