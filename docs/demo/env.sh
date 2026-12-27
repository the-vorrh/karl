# env.sh: what the demo's scripts share. they source it.
#
#   DEMO       the demo's own folder; it shows in the picture
#   KARL       the karl to run
#   PGHOST     where Postgres is, as libpq reads it; its tools on PATH
#   MODEL_URL  an OpenAI-compatible server, for crush, codex and opencode
#   MODEL      the model to ask it for

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
DEMO=${DEMO:-/private/tmp/orca}
KARL=${KARL:-$(command -v karl)}
MODEL_URL=${MODEL_URL:-http://127.0.0.1:8081/v1}
MODEL=${MODEL:-qwen4}
DB=karl_demo
W=$DEMO/home
# where claude code keeps the demo's sessions: in the account's own home.
SESSIONS=$HOME/.claude/projects/$(echo "$DEMO/claude" | tr / -)

t() { env -u TMUX tmux -L karl-demo -f "$DEMO/tmux.conf" "$@"; }
own_karl() { HOME=$W "$KARL" "$@" </dev/null; }
see() { t capture-pane -p -t "$1"; }

# say PANE WORDS: types them, and enter.
say() {
	t send-keys -t "$1" -l "$2"
	sleep 0.6
	t send-keys -t "$1" Enter
}

# still PANE: waits until the pane has not changed for three seconds.
still() {
	local was now same=0
	for _ in $(seq 180); do
		now=$(see "$1")
		if [ "$was" = "$now" ]; then same=$((same + 1)); else same=0; fi
		[ $same -ge 6 ] && return
		was=$now
		sleep 0.5
	done
	echo "never still: $1" >&2
	return 1
}

# collect: has the demo's karl read what was just said.
collect() {
	cp -R "$SESSIONS" "$W/.claude/projects/"
	own_karl update | head -1
}

# look: the look of the private tmux the agents are in.
look() {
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
}

# pane NAME FOLDER TITLE COMMAND...: opens an agent in a session of its own,
# with a title above it. only the settings named here reach it.
pane() {
	local name=$1 folder=$2 title=$3
	shift 3
	t new-session -d -s "$name" -x 55 -y 22 -c "$DEMO/$folder" \
		env -i PATH="$PATH" LANG=en_US.UTF-8 COLORTERM=truecolor \
		TERM=tmux-256color SHELL=/bin/bash "$@"
	t set -t "$name" status-left " $title "
}

# claude_pane NAME TITLE ARGUMENT...: opens claude code. its login is the
# account's, so it keeps the real home. it reads only the demo's settings.
claude_pane() {
	local name=$1 title=$2
	shift 2
	pane "$name" claude "$title" USER="$USER" HOME="$HOME" \
		CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 \
		claude --model haiku --permission-mode default \
		--setting-sources project --strict-mcp-config "$@"
}

# trust PANE: says yes if claude asks whether to trust the demo's folder.
trust() {
	see "$1" | grep -q 'Trust this folder' || return 0
	t send-keys -t "$1" Down
	sleep 0.4
	t send-keys -t "$1" Enter
	sleep 4
}
