# The completion of the applications and of the terminal modes, in zsh.
Source common.tape
Type "INTERACTIVE=1 fixtures/scene " Enter
Wait+Screen /❯/
Type "ouvrir --app "
Tab
Wait+Screen /unzip/
Sleep 300ms
Screenshot out/ouvrir-completion-app.png
Sleep 300ms
Ctrl+U
Type "ouvrir --terminal "
Tab
Wait+Screen /here/
Sleep 300ms
Screenshot out/ouvrir-completion-terminal.png
Sleep 300ms
