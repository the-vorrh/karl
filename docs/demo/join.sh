#!/bin/bash
# join.sh FOLDER: joins a take's five clips, two by two, into demo.gif. one
# pane moves at a time. the others hold their first or their last frame.
cd "${1:?the take to join}" || exit 1

long() { ffprobe -v error -show_entries format=duration -of csv=p=0 "$1".mp4; }
sum() { echo "$*" | tr ' ' '+' | bc -l; }
a=$(long 1-claude) b=$(long 2-crush) c=$(long 3-codex)
d=$(long 4-opencode) e=$(long 5-claude)
all=$(sum "$a" "$b" "$c" "$d" "$e")

plain="fps=12,setsar=1,format=rgb24"
# held SECONDS: stands on the first frame that long, and on the last after.
held() {
	echo "$plain,tpad=start_mode=clone:start_duration=$1:stop_mode=clone:stop_duration=$all"
}
ffmpeg -y -v error -i 1-claude.mp4 -i 2-crush.mp4 -i 3-codex.mp4 \
	-i 4-opencode.mp4 -i 5-claude.mp4 -filter_complex "
[0:v]$plain,tpad=stop_mode=clone:stop_duration=$(sum "$b" "$c" "$d")[told];
[4:v]$plain[asked];
[told][asked]concat=n=2:v=1[claude];
[1:v]$(held "$a")[crush];
[2:v]$(held "$(sum "$a" "$b")")[codex];
[3:v]$(held "$(sum "$a" "$b" "$c")")[opencode];
[claude][crush][codex][opencode]xstack=inputs=4:layout=0_0|w0_0|0_h0|w0_h0,
trim=duration=$all,split[picture][again];
[again]palettegen=max_colors=128[colours];
[picture][colours]paletteuse=dither=none:diff_mode=rectangle" demo.gif
echo "demo.gif: $all seconds, $(wc -c <demo.gif) bytes"
