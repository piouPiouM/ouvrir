# Adds two applications, and removes one of the configuration.
Source common.tape
Type "MASK_DATE=1 fixtures/scene info scan" Enter
Wait+Screen /enter save/
Type " jj "
Wait+Screen /2 selected/
Type "jj "
Wait+Screen /1 removed/
Sleep 300ms
Screenshot out/ouvrir-info-scan-select.png
Sleep 300ms
Enter
Wait+Screen /Remove 1 application/
Sleep 300ms
Screenshot out/ouvrir-info-scan-remove.png
Sleep 300ms
Type "y"
Wait+Screen /Removed from/
Sleep 300ms
Screenshot out/ouvrir-info-scan-done.png
Sleep 300ms
