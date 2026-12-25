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
	own_karl update | tail -1
}
