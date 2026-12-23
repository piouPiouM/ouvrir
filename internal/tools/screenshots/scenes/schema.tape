Source common.tape
Type "PIPE='jq -c .definitions.rule.properties.with.items.anyOf[]' fixtures/scene schema" Enter
Wait+Screen /"const":"zip-list"/
Sleep 300ms
Screenshot out/ouvrir-schema.png
Sleep 300ms
