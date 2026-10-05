# tiv state --console: browse everything in state from the terminal. Expands a
# resource's attributes, cycles to the module view (with a nested module), then
# searches for a resource and opens its nested attributes.
Source vhs/settings.tape
Output docs/gifs/state-console.gif
Set Height 760
Source vhs/project.tape

Type "tiv state --console" Enter
Wait+Screen /state console/
Sleep 2s

# Open a resource to see its attribute values, nested the way terraform keeps them.
Down
Sleep 600ms
Space
Sleep 3s
Space
Sleep 600ms

# The module view groups resources by module; a nested module names its parent.
Type "t"
Sleep 1500ms
Type "t"
Sleep 3s
Type "t"
Sleep 800ms

# Search jumps to the first match, here inside the nested module.
Type "/subnet" Enter
Sleep 1s
Space
Sleep 3s

Type "q"
Sleep 500ms
