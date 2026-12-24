Source common.tape
Type "fixtures/scene pick image.png" Enter
Wait+Screen /enter open/
Sleep 300ms
Screenshot out/ouvrir-pick.png
Sleep 300ms
Type "i"
Wait+Screen /hide app IDs/
Sleep 300ms
Screenshot out/ouvrir-pick-app-id.png
Sleep 300ms
Type "i"
Wait+Screen /show app IDs/
Type "a"
Wait+Screen /hide the other/
Sleep 300ms
Screenshot out/ouvrir-pick-all.png
Sleep 300ms
Type "a"
Wait+Screen /show \d+ other/
Type "/"
Wait+Screen /keep the filter/
Type "fire"
Wait+Screen /1 of/
Sleep 300ms
Screenshot out/ouvrir-pick-filter.png
Sleep 300ms
