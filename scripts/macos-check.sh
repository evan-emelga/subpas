#!/usr/bin/env bash
# Uses a built app on the test clip: scripts/macos-check.sh path/to/SubPas.app
set -euo pipefail
app=$1
root=$(cd "$(dirname "$0")/.." && pwd)
dir=$(mktemp -d -t subpas-check)
trap 'rm -rf "$dir"' EXIT
cp "$root/internal/job/testdata/clip.mkv" "$dir/My Movie.mkv"
"$root/scripts/late-subtitle.sh" > "$dir/download.srt"
# A short PATH proves that the app uses its own ffmpeg.
env PATH=/usr/bin:/bin "$app/Contents/MacOS/SubPas" match -mkv "$dir/My Movie.mkv" "$dir/download.srt" > "$dir/result.json"
jq -e '.sure and .method == "audio" and (.parts | length) == 1 and (.parts[0].shift + 12.5 | fabs) < 0.3' "$dir/result.json" > /dev/null \
  || { cat "$dir/result.json"; exit 1; }
test -s "$dir/My Movie.srt"
test -s "$dir/My Movie.subtitled.mkv"
echo "shift $(jq '.parts[0].shift' "$dir/result.json"), subtitle and MKV saved"
