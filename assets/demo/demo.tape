# Records assets/demo.gif. Run from the repository root:
#
#   go build -o gh-fork-cleanup && vhs assets/demo/demo.tape
#
# It talks to assets/demo/fake-gh, never to GitHub, so nothing real is shown or deleted.

Output assets/demo.gif

Set Shell "bash"
Set FontSize 15
Set Width 1100
Set Height 760
Set Padding 20
Set Theme "Dracula"
Set TypingSpeed 70ms

Hide
Type "export GH_PATH=$PWD/assets/demo/fake-gh PS1='$ '" Enter
Type 'gh() { shift; ./gh-fork-cleanup "$@"; }' Enter
Type "clear" Enter
Show

Type "gh fork-cleanup" Sleep 600ms Enter
Sleep 3s

# 1/5: has an open pull request
Type "n" Sleep 400ms Enter
Sleep 2500ms
# 2/5: has commits the parent does not have
Type "n" Sleep 400ms Enter
Sleep 2500ms
# 3/5: nothing to lose
Type "y" Sleep 400ms Enter
Sleep 4s
# 4/5: looks clean, but another branch has unpushed work
Type "y" Sleep 400ms Enter
Sleep 4s
Type "n" Sleep 400ms Enter
Sleep 2500ms
# 5/5: quit
Type "q" Sleep 400ms Enter
Sleep 5s
