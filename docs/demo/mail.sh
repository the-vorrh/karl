#!/bin/bash
# mail.sh NAME: records one take of karl mail, in the demo's folder
# takes/NAME, and joins it into mail.gif. two claude codes, ada and bo, have
# karl's Stop hook and no tool. nothing is typed in for a model.
. "$(dirname "$0")/env.sh"

take=$DEMO/takes/${1:?a name for the take}
"$HERE/world.sh" || exit 1
cp "$HERE/MAIL.md" "$DEMO/claude/CLAUDE.md"
cat >"$DEMO/claude/.claude/settings.json" <<X
{"disableAgentView": true, "spinnerTipsEnabled": false,
 "promptSuggestionEnabled": false, "awaySummaryEnabled": false,
 "hooks": {"Stop": [{"hooks": [{"type": "command",
  "command": "$KARL mail --hook --dir $DEMO/karl"}]}]}}
X
look
for name in ada bo; do
	claude_pane $name "$name, in claude code" --name $name --tools "" \
		--append-system-prompt "your name is $name."
	sleep 7
	trust $name
done
mkdir -p "$take" && cp "$HERE"/*.tape "$take" && cd "$take" || exit 1

# not recorded: robin says what each is to do, and both banners scroll away.
for hello in "hi ada, i'm robin. the orca is called Biscuit." \
	"her friends are a crab and a gull." \
	"the gull is the funny one."; do
	say ada "$hello"
	sleep 2
	still ada
done
for hello in "hi bo, i'm robin. the orca is called Biscuit." \
	"she has a round white patch over each eye." \
	"on page one she swims under a big full moon."; do
	say bo "$hello"
	sleep 2
	still bo
done
collect

for name in ada bo; do
	vhs "mail-$name.tape" >"$name.log" 2>&1 </dev/null ||
		{ tail -5 "$name.log"; see $name; exit 1; }
	still $name
	echo "== $name"
	see $name | grep -v '^ *$' | tee "$name.txt"
	collect
done
"$HERE/join-mail.sh" "$take"
"$HERE/world.sh" stop
