# Deployment

## Release contents

A release archive contains:

```text
bin/seven-framework-server
configs/application.example.yaml
migrations/mysql
migrations/postgres
migrations/postgres-baseline
web/dist
deploy/nginx/seven-framework.conf.example
LICENSE
NOTICE
README.md
SHA256SUMS
sbom.spdx.json
```

Verify the archive checksum and the internal `SHA256SUMS` before installation. Copy `application.example.yaml` to `application.yaml`, inject secrets outside the archive, and run migrations before switching traffic.

GitHub marks tags such as `v1.2.3-rc.1` as pre-releases. Stable tags such
as `v1.2.3` are eligible for Latest. Download the archive and its matching
`.sha256` file into the same directory, then run
`shasum -a 256 -c <archive>.sha256`. For all four archives, use the
release-level `shasum -a 256 -c SHA256SUMS` before extraction.

## Cache health

Read `data.cache.governance.state` on `/api/healthz`. A disabled layer reports
`disabled`. A cold layer reports `unchecked` until the first governed read
(such as `GET /api/dict-client/gender`). A successful check reports `healthy`.
Failed dependency checks or unsafe data report `degraded`. The existing
`readTrusted` flag stays false until the checks succeed.

## Service

Set the package root explicitly in a process manager:

```bash
/opt/seven-framework/bin/seven-framework-server serve \
  --home /opt/seven-framework
```

The same binary runs migrations and prints build identity. `version` exposes only version, commit, and build time.

## Nginx and Web

Copy `deploy/nginx/seven-framework.conf.example` and replace:

- `__WEB_LISTEN__` with a deployment listener;
- `__SERVER_NAME__` with the deployment domain;
- `__WEB_ROOT__` with the absolute `web/dist` path;
- `__SERVER_UPSTREAM__` with the local Go service host and port.

Configure TLS according to your environment. The template serves the SPA with `index.html` fallback and proxies only `/api/`. It intentionally contains no real domain, certificate path, account, key, or production port.

## Upgrade

Install a new release beside the old one, verify checksums, run migration inspection and upgrade, start the new service, confirm readiness, and atomically switch the active package path. Preserve a rollback package, but remember that forward-only database migrations may prevent application rollback after a schema change.
