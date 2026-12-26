#!/usr/bin/env bash
set -eu
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root/seven-framework-server"
failed=0
problem() { echo "✗ $1"; failed=1; }

if node -e 'const [major, minor] = process.versions.node.split(".").map(Number); process.exit(major > 20 || major === 20 && minor >= 19 ? 0 : 1)' 2>/dev/null; then
  echo "✓ Node.js $(node -v)"
else
  problem "Install Node.js 20.19 or newer."
fi
if version="$(pnpm --version 2>/dev/null)" && [[ "$version" == 10.* ]]; then
  echo "✓ pnpm $version"
else
  problem "Install pnpm 10."
fi
command -v openssl >/dev/null || problem "Install OpenSSL for local setup."
if host="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null)"; then
  echo "✓ Go installation $host"
  go run ./cmd/doctor "${SEVEN_FRAMEWORK_LOCAL_DIR:-$root/.local}/configs" || failed=1
else
  problem "Install Go 1.26+ or Go 1.25 with automatic toolchain selection."
fi
exit "$failed"
