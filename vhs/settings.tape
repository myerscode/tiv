# Shared look for every tiv recording. Sourced first by each tape; the tape
# then sets its own Output and Height. Run tapes from the repository root:
#
#   vhs vhs/plan-console.tape      # or: make gifs
#
# Dark theme to match the console's default palette; the window bar and
# rounded corners frame the GIF on the docs pages. No FontFamily: VHS's default
# stack picks JetBrains Mono where it is installed (CI installs it) and the
# system monospace elsewhere, whereas naming a missing font falls back badly.
Set Shell bash
Set FontSize 14
Set Width 1340
Set Theme "Catppuccin Mocha"
Set Padding 16
Set WindowBar Colorful
Set BorderRadius 8
Set CursorBlink false
Set TypingSpeed 40ms
Set Framerate 24
Set WaitTimeout 20s
