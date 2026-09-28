# Hidden setup shared by every recording: the binary built at the repository
# root stands in for an installed tiv, and the Trenta sample becomes a project
# directory so the recorded commands are the ones a user types from their own
# project, with plan.json and state.json picked up by default.
Hide
Type "export PATH=$PWD:$PATH && rm -rf /tmp/brew-and-bean && mkdir -p /tmp/brew-and-bean && cp samples/Trenta/plan.json samples/Trenta/state.json /tmp/brew-and-bean/ && cd /tmp/brew-and-bean && clear" Enter
Sleep 500ms
Show
Sleep 500ms
