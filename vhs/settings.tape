# Shared look for every tiv recording. Sourced first by each tape; the tape
# then sets its own Output and Height. Run tapes from the repository root:
#
#   vhs vhs/plan-console.tape      # or: make gifs
#
# Dark theme to match the console's default palette; the window bar and
# rounded corners frame the GIF on the docs pages. The font is named so a local
# recording matches CI, where the VHS action installs JetBrains Mono; install it
# locally with `brew install --cask font-jetbrains-mono`.
Set Shell bash
Set FontFamily "JetBrains Mono"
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
