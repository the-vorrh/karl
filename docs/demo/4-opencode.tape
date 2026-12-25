# opencode, a new session, is asked for that.
Output "4-opencode.mp4"
Source look.tape

Hide
Type@2ms "unset TMUX; clear; exec tmux -L karl-demo attach -t opencode"
Enter
Sleep 2500ms
Show
Sleep 600ms
Type "what is the orca afraid of?"
Sleep 500ms
Enter
Sleep 2500ms

# the rest of the wait is not recorded.
Hide
Wait+Screen@100s /tok.s/
Sleep 1200ms
Show
Sleep 4500ms
