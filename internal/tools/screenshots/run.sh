#!/usr/bin/env bash
# Takes the screenshots of every scene into assets/screenshots/, in a container that holds
# a fake machine. See README.md.
set -euo pipefail

image=localhost/ouvrir-screenshots

die() {
	echo "screenshots: $1" >&2
	exit 1
}

here="$(cd "$(dirname "$0")" && pwd -P)"
root="$(cd "$here/../../.." && pwd -P)"
engine="$(command -v podman || command -v docker)" || die "podman or docker is required"
shots="$(sed -n 's|^Screenshot out/\(.*\)\.png$|\1|p' "$here"/scenes/*.tape)"
twice="$(sort <<<"$shots" | uniq -d)"
[[ -z $twice ]] || die "several scenes take the same screenshot: $twice"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir "$work/out"
cp -R "$here"/{common.tape,fixtures,scenes,to-webp.sh} "$work"
(cd "$root" && CGO_ENABLED=0 GOOS=linux go build -o "$work/ouvrir" ./cmd/ouvrir)

"$engine" build -q -t "$image" -f "$here/Containerfile" "$here" >/dev/null
record() {
	"$engine" run --rm --security-opt label=disable -v "$work:/work" "$image" "scenes/$1.tape" >"$work/$1.log" 2>&1 ||
		{ cat "$work/$1.log" >&2 && die "scene $1 failed"; }
}
export -f record die
export engine work image
printf '%s\n' "$here"/scenes/*.tape | sed 's|.*/||; s|\.tape$||' | xargs -P 4 -I {} bash -c 'record "$1"' _ {}

for name in $shots; do
	[[ -s $work/out/$name.png ]] || die "$name: no screenshot"
done
"$engine" run --rm --security-opt label=disable -v "$work:/work" --entrypoint ./to-webp.sh "$image"
cp "$work"/out/*.webp "$root/assets/screenshots/"
echo "$(wc -w <<<"$shots") screenshots in assets/screenshots/"
