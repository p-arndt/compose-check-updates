# Still frames for the README, recorded in the same throwaway world as the demo.
#
# Never run this tape directly — `just screenshots` hands it to scripts/demo.mjs,
# which builds ccu, seeds the stacks and starts the fake registry first.

# vhs insists on a recording; the stills are the point, so it goes to /tmp.
Output "/tmp/ccu-screenshots.gif"

Require ccu

Set Shell "bash"
Set FontSize 15
Set Width 1500
Set Height 560
Set Padding 26
Set Margin 18
Set MarginFill "#1a1420"
Set BorderRadius 10
Set Theme "Catppuccin Mocha"
Set TypingSpeed 20ms

Hide
Type "source $DEMO_SETUP" Enter
Type "clear" Enter
Show

# Everything ticked, so the hero shot shows every file and what `a` would write.
# space on a file header ticks the whole file; the four headers sit 3, 3 and 4
# entries apart (data 2, media 2, monitoring 3, proxy 2 updates).
Type "ccu" Enter
Wait+Screen /update\(s\) found in/
Sleep 1000ms
Up 30
Space
Down 3
Space
Down 3
Space
Down 4
Space
Wait+Screen /ticked 2 updates in proxy/
Sleep 800ms
Screenshot assets/tui.png

# traefik is the last row (down 30 clamps there); ← steps it from the major to the newest 2.11.x,
# the choice the TUI exists for, and the details panel lists every candidate.
Down 30
Sleep 800ms
Left
Wait+Screen /v2.11.4/
Sleep 1200ms
Screenshot assets/tui-details.png
# vhs drops a Screenshot that is the tape's last command.
Sleep 500ms
