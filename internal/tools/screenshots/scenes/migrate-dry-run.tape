Source common.tape
Type "CONFIG=v1 fixtures/scene migrate -n" Enter
Wait+Screen /version: 2/
Sleep 300ms
Screenshot out/ouvrir-migrate-dry-run.png
Sleep 300ms
