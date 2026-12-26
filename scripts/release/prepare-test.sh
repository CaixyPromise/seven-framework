#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

for version in 1.2.3-alpha.1 1.2.3-beta.1 1.2.3-rc.2 1.2.3; do
  dir="$tmp/$version"
  mkdir "$dir"
  for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
    file="seven-framework-server_${version}_$platform.tar.gz"
    printf '%s\n' "$platform" > "$dir/$file"
    (cd "$dir" && shasum -a 256 "$file" > "$file.sha256")
  done
  expected=true
  if [[ "$version" == 1.2.3 ]]; then expected=false; fi
  [[ "$(./prepare.sh "v$version" "$dir")" == "prerelease=$expected" ]]
  (cd "$dir" && shasum -a 256 -c SHA256SUMS --quiet)
  echo "v$version prerelease=$expected checksums OK"
done

reject() {
  if ./prepare.sh v1.2.3 "$dir" >/dev/null 2>&1; then
    echo "Invalid release accepted: $1" >&2
    exit 1
  fi
  echo "Rejected $1"
}
shasum -a 256 "$dir/$file" > "$dir/$file.sha256"
reject "absolute path"
(cd "$dir" && shasum -a 256 "$file" > "$file.sha256")
echo tampered >> "$dir/$file"
reject "modified archive"
mv "$dir/$file" "$tmp/missing"
reject "missing archive"
