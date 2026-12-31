# Safe openpair demo: shows how the commands are used without running setup/up/down.
# Requires `vhs` and a built binary at bin/openpair.
# Generate with: vhs docs/demo.tape

Output docs/screenshots/demo.gif
Set FontSize 22
Set Width 1120
Set Height 700
Set Theme "Dracula"
Set Padding 28
Set Shell bash
Set TypingSpeed 50ms

Require bin/openpair

Type "clear"
Enter
Sleep 400ms

Type "# openpair securely connects OpenCode Mobile to your desktop"
Enter
Sleep 700ms

Type "# 1. Configure once"
Enter
Type "bin/openpair setup --help"
Enter
Sleep 2s

Type "# 2. Start everything in the background"
Enter
Type "bin/openpair up --help"
Enter
Sleep 2s

Type "# 3. Pair your phone"
Enter
Type "bin/openpair pair --help"
Enter
Sleep 2s

Type "# 4. Check what is running"
Enter
Type "bin/openpair status"
Enter
Sleep 2s

Type "# 5. Stop everything when you are done"
Enter
Type "bin/openpair down --help"
Enter
Sleep 2s

Type "# Optional: remove openpair files completely"
Enter
Type "bin/openpair cleanup --help"
Enter
Sleep 2s

Type "# LAN-only: trust the local certificate once"
Enter
Type "bin/openpair cert --help"
Enter
Sleep 2s
