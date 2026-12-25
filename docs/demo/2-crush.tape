# crush, a new session, is asked for it.
Output "2-crush.mp4"
Source look.tape

Hide
Type@2ms "unset TMUX; clear; exec tmux -L karl-demo attach -t crush"
Enter
Sleep 2500ms
Show
Sleep 600ms
Type "what did we name the orca?"
Sleep 500ms
Enter
Sleep 2500ms

# the rest of the wait is not recorded.
Hide
Wait+Screen@100s /local in [0-9]/
Sleep 1200ms
Show
Sleep 4500ms
