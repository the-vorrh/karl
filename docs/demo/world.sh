#!/bin/bash
# world.sh: makes the demo's world new: a karl, a database and a home of its
# own, and four agents that know only that karl. nothing of yours is in it.
# world.sh stop: stops what is running, and leaves the files.
. "$(dirname "$0")/env.sh"

t kill-server 2>/dev/null
# crush, codex and opencode may leave a helper running. only the demo's stop.
for pid in $(pgrep -f 'opencode|codex'); do
	ps eww -o command= -p "$pid" | grep -qF "HOME=$W" && kill "$pid"
done
[ -e "$W/.config/karl/config" ] && own_karl stop >/dev/null 2>&1
while pgrep -f "$KARL serve" | xargs -I{} ps eww -o command= -p {} |
	grep -qF "HOME=$W"; do sleep 0.5; done
[ "$1" = stop ] && exit 0

# it empties only a folder that it made.
if [ -e "$DEMO" ]; then
	[ -e "$DEMO/.karl-demo" ] || { echo "not the demo's: $DEMO" >&2; exit 1; }
	find "$DEMO" -mindepth 1 -maxdepth 1 ! -name takes -exec rm -r {} +
fi
[ -d "$SESSIONS" ] && find "$SESSIONS" -name '*.jsonl' -delete
mkdir -p "$DEMO"/{karl,claude/.claude,codex,crush,opencode,takes} \
	"$W"/.config/karl "$W"/.claude/projects "$W"/.codex || exit 1
touch "$DEMO/.karl-demo"
dropdb --if-exists $DB 2>/dev/null
createdb $DB || exit 1

cat >"$W/.config/karl/config" <<X
dir $DEMO/karl
database postgres:///$DB?host=$PGHOST&user=$USER
port 7499
min-free-gb 5
memory-mb 40
person robin
home claude $W/.claude/projects
home codex $W/.codex
home opencode $W/.local/share/opencode/opencode.db
home crush $DEMO/crush/.crush/crush.db
X

server="\"command\":\"$KARL\",\"args\":[\"mcp\",\"--dir\",\"$DEMO/karl\"]"
echo "{\"mcpServers\":{\"karl\":{$server}}}" >"$DEMO/mcp.json"
cat >"$DEMO/claude/.claude/settings.json" <<X
{"disableAgentView": true, "spinnerTipsEnabled": false,
 "promptSuggestionEnabled": false, "awaySummaryEnabled": false,
 "permissions": {"allow": ["mcp__karl__karl"]}}
X
cat >"$DEMO/crush/crush.json" <<X
{"providers": {"local": {"type": "openai-compat", "base_url": "$MODEL_URL",
  "api_key": "none",
  "extra_body": {"chat_template_kwargs": {"enable_thinking": false}},
  "models": [{"id": "$MODEL", "name": "$MODEL", "context_window": 65536,
    "default_max_tokens": 4096}]}},
 "models": {"large": {"model": "$MODEL", "provider": "local"},
  "small": {"model": "$MODEL", "provider": "local"}},
 "options": {"disabled_tools": ["bash", "edit", "multiedit", "write", "view",
  "ls", "grep", "glob", "fetch", "agentic_fetch", "agent", "download",
  "sourcegraph", "todos"]},
 "mcp": {"karl": {"type": "stdio", $server}},
 "permissions": {"allowed_tools": ["mcp_karl_karl"]}}
X
cat >"$DEMO/opencode/opencode.json" <<X
{"model": "local/$MODEL", "small_model": "local/$MODEL",
 "share": "disabled", "autoupdate": false,
 "provider": {"local": {"npm": "@ai-sdk/openai-compatible", "name": "local",
  "options": {"baseURL": "$MODEL_URL", "apiKey": "none"},
  "models": {"$MODEL": {"name": "$MODEL"}}}},
 "mcp": {"karl": {"type": "local", "enabled": true,
  "command": ["$KARL", "mcp", "--dir", "$DEMO/karl"]}}}
X
cat >"$W/.codex/config.toml" <<X
model = "$MODEL"
model_provider = "local"
approval_policy = "never"
sandbox_mode = "read-only"
[model_providers.local]
name = "local"
base_url = "$MODEL_URL"
wire_api = "responses"
[mcp_servers.karl]
command = "$KARL"
args = ["mcp", "--dir", "$DEMO/karl"]
[projects."$DEMO/codex"]
trust_level = "trusted"
X
for a in codex crush opencode; do cp "$HERE/AGENTS.md" "$DEMO/$a/"; done
cp "$HERE/AGENTS.md" "$DEMO/claude/CLAUDE.md"
own_karl start
