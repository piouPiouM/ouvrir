#!/usr/bin/env sh
# Downloads the fonts of the logo lockup into the git-ignored fonts/ next to this script.
set -eu

dir="$(cd "$(dirname "$0")" && pwd)/fonts"
mkdir -p "$dir"

fetch() {
	[ -s "$dir/$1" ] && return
	curl -fsSL -o "$dir/$1.part" "$2"
	mv "$dir/$1.part" "$dir/$1"
	echo "Downloaded $dir/$1"
}

fetch JetBrainsMono-ExtraBold.ttf \
	https://github.com/JetBrains/JetBrainsMono/raw/v2.304/fonts/ttf/JetBrainsMono-ExtraBold.ttf
fetch SpaceGrotesk-Bold.ttf \
	https://github.com/floriankarsten/space-grotesk/raw/2.0.0/fonts/ttf/static/SpaceGrotesk-Bold.ttf
