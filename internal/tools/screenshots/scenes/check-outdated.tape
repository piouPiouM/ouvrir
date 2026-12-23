Source common.tape
Type "CONFIG=v1 fixtures/scene check" Enter
Wait+Screen /It still works[^$]*cmd/
Sleep 300ms
Screenshot out/ouvrir-check-outdated.png
Sleep 300ms
