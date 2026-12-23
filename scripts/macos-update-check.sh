#!/usr/bin/env bash
# Updates an old app with a new disk image, from a release server on this
# computer: scripts/macos-update-check.sh path/to/old/SubPas.app path/to/new.dmg
# The old app must have testVersion 0.0.1 and testReleases http://127.0.0.1:8123.
set -euo pipefail
old=$1 image=$2
name=$(basename "$image")
version=${name#SubPas-}
version=${version%-macos.dmg}
dir=$(mktemp -d -t subpas-update)
cache=$HOME/Library/Caches/SubPas/update
mkdir -p "$dir/latest/download" "$dir/download/v$version" "$dir/My Apps"
cp -R "$old" "$dir/My Apps/SubPas.app"
cp "$image" "$dir/download/v$version/"
(cd "$(dirname "$image")" && shasum -a 256 "$name") > "$dir/latest/download/SHA256SUMS.txt"
python3 -m http.server 8123 --bind 127.0.0.1 --directory "$dir" > "$dir/server.log" 2>&1 &
trap 'kill %1' EXIT
app="$dir/My Apps/SubPas.app"
wait_for() { # seconds, then a command
  for ((i = 0; i < $1 * 2; i++)); do "${@:2}" 2>/dev/null && return; sleep 0.5; done
  echo "timeout: ${*:2}"; cat "$dir"/*.log; exit 1
}
now() { plutil -extract CFBundleShortVersionString raw "$app/Contents/Info.plist"; }
is_new() { [ "$(now)" = "$version" ]; }
wait_for 20 curl -fs -o /dev/null http://127.0.0.1:8123/latest/download/SHA256SUMS.txt

"$app/Contents/MacOS/SubPas" 2> "$dir/app.log" &
pid=$!
wait_for 60 test -s "$cache/$name"
sleep 2
echo "running $(now), downloaded $version"
# This is the normal way to quit, so the app installs the update.
swift - <<SWIFT
import AppKit
NSRunningApplication(processIdentifier: $pid)?.terminate()
SWIFT
wait_for 60 is_new
wait "$pid" || true
codesign --verify --deep --strict "$app"
[ -z "$(ls -A "$dir/My Apps" | grep -v '^SubPas.app$')" ] || { ls -A "$dir/My Apps"; exit 1; }
"$(dirname "$0")/macos-check.sh" "$app"
echo "updated to $(now)"
