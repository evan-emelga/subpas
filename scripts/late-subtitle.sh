#!/usr/bin/env bash
# Writes a subtitle for internal/job/testdata/clip.mkv that is 12.5 seconds late.
set -euo pipefail
awk '
  function stamp(ms) { return sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000) }
  { a = $1 - 600000; b = $2 - 600000 }
  a >= 1000 && b <= 420000 { printf "%d\n%s --> %s\nBaris %d\n\n", ++n, stamp(a+12500), stamp(b+12500), n }
' "$(dirname "$0")/../internal/align/testdata/friday.en.times"
