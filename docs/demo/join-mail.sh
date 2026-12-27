#!/bin/bash
# join-mail.sh FOLDER: joins a take's two clips, side by side, into mail.gif.
# ada's moves first, then holds its last frame while bo's moves.
cd "${1:?the take to join}" || exit 1

long() { ffprobe -v error -show_entries format=duration -of csv=p=0 "$1".mp4; }
a=$(long mail-ada) b=$(long mail-bo)
all=$(echo "$a + $b" | bc -l)

plain="fps=12,setsar=1,format=rgb24"
ffmpeg -y -v error -i mail-ada.mp4 -i mail-bo.mp4 -filter_complex "
[0:v]$plain,tpad=stop_mode=clone:stop_duration=$b[ada];
[1:v]$plain,tpad=start_mode=clone:start_duration=$a[bo];
[ada][bo]hstack=inputs=2,trim=duration=$all,split[picture][again];
[again]palettegen=max_colors=128[colours];
[picture][colours]paletteuse=dither=none:diff_mode=rectangle" mail.gif
echo "mail.gif: $all seconds, $(wc -c <mail.gif) bytes"
