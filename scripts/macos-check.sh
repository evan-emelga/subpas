#!/usr/bin/env bash
# Uses a built app on the test clip: scripts/macos-check.sh path/to/SubPas.app
set -euo pipefail
app=$1
root=$(cd "$(dirname "$0")/.." && pwd)
for arch in arm64 x86_64; do
  lipo "$app/Contents/MacOS/SubPas" -verify_arch $arch && arch -$arch /usr/bin/true 2>/dev/null || { echo "$arch: not available here, skipped"; continue; }
  dir=$(mktemp -d -t subpas-check)
  cp "$root/internal/job/testdata/clip.mkv" "$dir/My Movie.mkv"
  "$root/scripts/late-subtitle.sh" > "$dir/download.srt"
  # A short PATH proves that the app uses its own ffmpeg.
  env PATH=/usr/bin:/bin arch -$arch "$app/Contents/MacOS/SubPas" match -mkv "$dir/My Movie.mkv" "$dir/download.srt" > "$dir/result.json"
  jq -e '.sure and .method == "audio" and (.parts | length) == 1 and (.parts[0].shift + 12.5 | fabs) < 0.3' "$dir/result.json" > /dev/null \
    || { cat "$dir/result.json"; exit 1; }
  test -s "$dir/My Movie.srt"
  test -s "$dir/My Movie.subtitled.mkv"
  echo "$arch: shift $(jq '.parts[0].shift' "$dir/result.json"), subtitle and MKV saved"
done
