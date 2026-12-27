#!/bin/bash
# open.sh: opens the four agents, each in a session of a private tmux, with
# its name and "waits cut" above it.
. "$(dirname "$0")/env.sh"

look
# claude knows only the demo's karl.
claude_pane claude "claude code" --mcp-config "$DEMO/mcp.json"
pane crush crush crush USER=robin HOME="$W" CRUSH_DISABLE_METRICS=1 \
	CRUSH_DISABLE_PROVIDER_AUTO_UPDATE=1 crush
pane codex codex codex USER=robin HOME="$W" CODEX_HOME="$W/.codex" codex
pane opencode opencode opencode USER=robin HOME="$W" opencode
# crush's grey on its blue is about 5 to 1. this makes it about 10.
t set -p -t crush "pane-colours[102]" "#c8c4d4"
