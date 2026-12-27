# ada is told something that bo should know.
Output "mail-ada.mp4"
Source look.tape

Hide
Type@2ms "unset TMUX; clear; exec tmux -L karl-demo attach -t ada"
Enter
Sleep 2500ms
Show
Sleep 600ms
Type "Biscuit is afraid of the moon now. let bo know."
Sleep 500ms
Enter
Sleep 1500ms

# the rest of the wait is not recorded.
Hide
Wait+Screen@100s /⏺[^❯]*km.bo/
Sleep 1500ms
Show
Sleep 3500ms
