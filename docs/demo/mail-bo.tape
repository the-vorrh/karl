# bo, asked about something else, is given ada's message before the turn ends.
Output "mail-bo.mp4"
Source look.tape

Hide
Type@2ms "unset TMUX; clear; exec tmux -L karl-demo attach -t bo"
Enter
Sleep 2500ms
Show
Sleep 600ms
Type "what are you drawing for page one?"
Sleep 500ms
Enter

# from here nothing is cut: the message comes by itself.
Wait+Screen@60s /for bo[^❯]*⏺[^❯]*for [0-9]+s/
Sleep 6s
