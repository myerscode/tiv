# tiv plan --console: review a plan in the terminal. Opens a change, searches
# for the replacement and sees why it happens, follows a dependency to what it
# affects, then cycles the graph, list and module views.
Source vhs/settings.tape
Output docs/gifs/plan-console.gif
Set Height 760
Source vhs/project.tape

Type "tiv plan --console" Enter
Wait+Screen /plan console/
Sleep 2s

# Move down the first column and open a change into its diff.
Down
Sleep 600ms
Down
Sleep 600ms
Space
Sleep 2500ms
Space
Sleep 600ms

# Search for the queue being replaced; the diff says why and which attribute
# forces it.
Type "/barista" Enter
Sleep 1s
Space
Sleep 3500ms

# Follow the edge to the right to a resource that uses the queue.
Right
Sleep 1500ms
Space
Sleep 2500ms

# Collapse everything and cycle the three readings: graph, list, modules.
Type "x"
Sleep 600ms
Type "t"
Sleep 2500ms
Type "t"
Sleep 3s

Type "q"
Sleep 500ms
