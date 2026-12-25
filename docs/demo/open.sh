#!/bin/bash
# open.sh: opens the four agents, each in a session of a private tmux, with
# its name and "waits cut" above it.
. "$(dirname "$0")/env.sh"

cat >"$DEMO/tmux.conf" <<'X'
set -g default-terminal "tmux-256color"
set -ga terminal-overrides ",*:RGB"
set -g status-position top
set -g status-style "bg=#3a2d5c,fg=#f5f2ea"
set -g window-status-format ""
set -g window-status-current-format ""
set -g status-right " waits cut "
set -g status-left-length 40
set -g escape-time 0
set -g prefix None
set -g default-shell /bin/bash
X

# pane NAME TITLE COMMAND...: only the settings named here reach an agent.
pane() {
	local name=$1 title=$2
	shift 2
	t new-session -d -s "$name" -x 55 -y 22 -c "$DEMO/$name" \
		env -i PATH="$PATH" LANG=en_US.UTF-8 COLORTERM=truecolor \
		TERM=tmux-256color SHELL=/bin/bash "$@"
	t set -t "$name" status-left " $title "
}

# claude code's login is the account's, so it keeps the real home. it reads
# only this folder's settings, and knows only the demo's karl.
pane claude "claude code" USER="$USER" HOME="$HOME" \
	CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 \
	claude --model haiku --permission-mode default \
	--setting-sources project --strict-mcp-config \
	--mcp-config "$DEMO/mcp.json"
pane crush crush USER=robin HOME="$W" CRUSH_DISABLE_METRICS=1 \
	CRUSH_DISABLE_PROVIDER_AUTO_UPDATE=1 crush
pane codex codex USER=robin HOME="$W" CODEX_HOME="$W/.codex" codex
pane opencode opencode USER=robin HOME="$W" opencode
# crush's grey on its blue is about 5 to 1. this makes it about 10.
t set -p -t crush "pane-colours[102]" "#c8c4d4"
