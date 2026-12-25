# claude is told the orca's name.
Output "1-claude.mp4"
Source look.tape

Hide
Type@2ms "unset TMUX; clear; exec tmux -L karl-demo attach -t claude"
Enter
Sleep 2500ms
Show
Sleep 600ms
Type "we named the orca Biscuit. don't let anyone rename her."
Sleep 500ms
Enter
Sleep 1500ms

# the rest of the wait is not recorded.
Hide
Wait+Screen@100s /⏺[^❯]*Biscuit/
Sleep 1200ms
Show
Sleep 2500ms
