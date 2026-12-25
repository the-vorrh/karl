# codex is told something nobody else was.
Output "3-codex.mp4"
Source look.tape

Hide
Type@2ms "unset TMUX; clear; exec tmux -L karl-demo attach -t codex"
Enter
Sleep 2500ms
Show
Sleep 600ms
Type "new fact: Biscuit is afraid of the moon."
Sleep 500ms
Enter
Sleep 2s

# the rest of the wait is not recorded.
Hide
Wait+Screen@100s /Worked for/
Sleep 1200ms
Show
Sleep 3s
