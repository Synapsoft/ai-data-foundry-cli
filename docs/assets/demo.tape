# Records docs/assets/demo.gif for the README with VHS (https://github.com/charmbracelet/vhs).
#
# Prerequisites (recording runs a real parse and uses credits):
#   - aidf on PATH, logged in (aidf login) with a default project that has an active flow
#   - a public, non-confidential sample named contract.pdf in the current directory
# Run from that directory:  vhs <repo>/docs/assets/demo.tape
# Then copy demo.gif to docs/assets/demo.gif and reference it at the top of README.md and README.<lang>.md.
# Until then the READMEs show docs/assets/demo.svg, a still of the CLI's output for the same kind of session.

Output demo.gif

Set Shell "bash"
Set FontSize 18
Set Width 1100
Set Height 520
Set Padding 24
Set TypingSpeed 45ms

Hide
Type "rm -f contract.md && clear" Enter
Show

Type "aidf parse contract.pdf --output md"
Sleep 500ms
Enter
Wait+Screen@120s /contract\.md/
Sleep 1s

Type "head -n 15 contract.md"
Sleep 500ms
Enter
Sleep 5s
