# claude, in the first session, is asked for it too.
Output "5-claude.mp4"
Source look.tape

Hide
Type@2ms "unset TMUX; clear; exec tmux -L karl-demo attach -t claude"
Enter
Sleep 2500ms
Show
Sleep 600ms
Type "what is Biscuit afraid of?"
Sleep 500ms
Enter
Sleep 2500ms

# the rest of the wait is not recorded.
Hide
Wait+Screen@100s /moon/
Sleep 1200ms
Show
Sleep 6s
