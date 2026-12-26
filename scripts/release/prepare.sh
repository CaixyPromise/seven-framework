#!/usr/bin/env bash
# Validate every downloaded artifact before creating the GitHub release.
set -euo pipefail
tag="${1:?expected a version tag}"
cd "${2:?expected the artifact directory}"
if [[ ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]]; then
  echo "Invalid version tag: $tag" >&2
  exit 1
fi
prerelease=false
if [[ "${tag%%+*}" == *-* ]]; then prerelease=true; fi

for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
  file="seven-framework-server_${tag#v}_$platform.tar.gz"
  [[ -s "$file" ]] || { echo "Missing $file" >&2; exit 1; }
  # Compare the filename too, so renamed or absolute paths cannot slip through.
  shasum -a 256 "$file" | cmp - "$file.sha256"
  cat "$file.sha256"
done > SHA256SUMS
printf 'prerelease=%s\n' "$prerelease"
