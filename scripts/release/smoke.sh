#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cd "$(dirname "$SEVEN_ARCHIVE")"
archive="$(basename "$SEVEN_ARCHIVE")"
# Verify the selected file, even if the archive has been renamed.
expected="$(awk 'NR == 1 {print $1}' "$archive.sha256")"
printf '%s  %s\n' "$expected" "$archive" | shasum -a 256 -c -
tar -xzf "$archive" -C "$tmp"
cd "$tmp"/seven-framework-server_*
shasum -a 256 -c SHA256SUMS --quiet
export SEVEN_SMOKE_RELEASE_DIR="$PWD"
cd "$root/seven-framework-server"
go test -v -count=1 -timeout=20m ./test/smoke
