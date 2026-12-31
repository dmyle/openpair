# Records the openpair flow. This REALLY runs setup, up, status, pair, cert and down.
# From the repo root: vhs docs/demo.tape

Output docs/screenshots/demo.gif

Require bin/openpair

Set Shell bash
Set FontSize 22
Set Width 1120
Set Height 850
Set Padding 28
Set TypingSpeed 40ms

# Everforest Dark (medium)
Set Theme { "name": "Everforest", "background": "#2d353b", "foreground": "#d3c6aa", "cursor": "#d3c6aa", "selection": "#543a48", "black": "#475258", "red": "#e67e80", "green": "#a7c080", "yellow": "#dbbc7f", "blue": "#7fbbb3", "magenta": "#d699b6", "cyan": "#83c092", "white": "#d3c6aa", "brightBlack": "#859289", "brightRed": "#e67e80", "brightGreen": "#a7c080", "brightYellow": "#dbbc7f", "brightBlue": "#7fbbb3", "brightMagenta": "#d699b6", "brightCyan": "#83c092", "brightWhite": "#d3c6aa" }

# Set up the shell off camera
Hide
Type "export PATH=$PWD/bin:$PATH && clear"
Enter
Show

Type "openpair"
Sleep 1s
Enter
Sleep 5s
Ctrl+L

Type "openpair setup"
Enter
Sleep 5s
Ctrl+L

Type "openpair up"
Enter
Sleep 5s
Ctrl+L

Type "openpair pair"
Enter
Sleep 5s
Ctrl+L

Type "openpair down"
Enter
Sleep 3s
Ctrl+L
