# tiv diff: compare the plan from main with the plan from a pull request, and
# see the change each one makes that the other does not.
Source vhs/settings.tape
Output docs/gifs/diff.gif
Set Height 340
Source vhs/project.tape
# The project's plan becomes the base; vhs/diff-head.jq makes the pull request's
# plan from it (needs jq). $OLDPWD is the repository root, left by project.tape.
Hide
Type@1ms `mv plan.json base.json && jq -f "$OLDPWD/vhs/diff-head.jq" base.json > head.json && clear` Enter
Sleep 500ms
Show
Sleep 500ms
Type "tiv diff base.json head.json" Enter
Wait+Screen /same in both/
Sleep 5s
