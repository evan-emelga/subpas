#!/usr/bin/env bash
# Writes the version of a tag (refs/tags/v1.2.3) to wails.json and prints
# VERSION=1.2.3. For other refs, it prints the version that is in wails.json.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ${1:-} =~ ^refs/tags/v([0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
  jq --arg v "${BASH_REMATCH[1]}" '.info.productVersion = $v' wails.json > wails.json.new
  mv wails.json.new wails.json
elif [[ ${1:-} == refs/tags/* ]]; then
  echo "the tag must look like v1.2.3" >&2
  exit 1
fi
echo "VERSION=$(jq -r .info.productVersion wails.json)"
