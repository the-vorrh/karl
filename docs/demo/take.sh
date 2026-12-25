#!/bin/bash
# take.sh NAME: records one take, in the demo's folder takes/NAME, and joins
# it. nothing is typed in for a model: what it says is what is recorded.
. "$(dirname "$0")/env.sh"

take=$DEMO/takes/${1:?a name for the take}
"$HERE/world.sh" && "$HERE/open.sh" || exit 1
mkdir -p "$take" && cp "$HERE"/*.tape "$take" && cd "$take" || exit 1
sleep 7

# the first time, claude asks whether to trust the demo's folder.
if see claude | grep -q 'Trust this folder'; then
	t send-keys -t claude Down
	sleep 0.4
	t send-keys -t claude Enter
	sleep 4
fi

# not recorded: robin says hello, which scrolls claude's banner away.
for hello in "hi, i'm robin. we're making a picture book about an orca." \
	"her friends are a crab and a gull." "the gull is the funny one."; do
	say claude "$hello"
	sleep 2
	still claude
done

for tape in 1-claude 2-crush 3-codex 4-opencode 5-claude; do
	vhs "$tape.tape" >"$tape.log" 2>&1 </dev/null ||
		{ tail -5 "$tape.log"; exit 1; }
	pane=${tape#*-}
	still "$pane"
	echo "== $tape"
	see "$pane" | grep -v '^ *$' | tee "$tape.txt"
	case $pane in claude | codex) collect ;; esac
done
"$HERE/join.sh" "$take"
"$HERE/world.sh" stop
