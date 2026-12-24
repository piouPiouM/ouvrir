Source common.tape
Type "MASK_DATE=1 fixtures/scene pick demo.mp4" Enter
Wait+Screen /not in rules/
Sleep 300ms
Screenshot out/ouvrir-pick-tags.png
Sleep 300ms
Type "/"
Wait+Screen /keep the filter/
Type "mpv"
Wait+Screen /1 of/
Enter
Wait+Screen /add to the rules/
Type "d"
Wait+Screen /is the default/
Sleep 300ms
Screenshot out/ouvrir-pick-default.png
Sleep 300ms
