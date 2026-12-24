#!/bin/bash
# Converts the screenshots out/*.png to WebP, in the container, without their empty bottom:
# every image keeps the same width.
set -euo pipefail

background=60 # luma: just above the 53 of the background of common.tape
margin=10

for png in out/*.png; do
	size="$(ffprobe -v error -show_entries stream=width,height -of csv=p=0:s=x "$png")"
	IFS=x read -r width height <<<"$size"
	bottom="$(ffmpeg -hide_banner -i "$png" -vf "format=gray,bbox=min_val=$background" -f null - 2>&1 | sed -n 's/.* y2:\([0-9]*\).*/\1/p')"
	[[ -n $bottom ]] || { echo "$png: empty screenshot" >&2 && exit 1; }
	crop=$((bottom + margin < height ? bottom + margin : height))
	cwebp -quiet -lossless -z 9 -noalpha -crop 0 0 "$width" "$crop" "$png" -o "${png%.png}.webp"
done
