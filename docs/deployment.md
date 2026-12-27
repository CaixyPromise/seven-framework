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

## Console setup and deployment verification

Set `sso.frontendLoginUrl` to the browser login URL before creating the first
owner. For example, `https://console.example.org/login` registers exactly
`https://console.example.org/oidc/callback/authorization-console` in the owner
transaction. Local development supports an explicit loopback port. The runtime
fallback and request headers do not add callbacks. Existing installations retain
their registrations. When moving a console, register the new exact callback in
the SSO client settings and update the configuration before switching traffic.

After setup and on every upgrade, run this command with the service's working
directory, environment and configuration. Use the same database as the API.

```bash
/opt/seven-framework/bin/seven-framework-server verify --config-dir ./configs
```

Use `--api https://console.example.org/api` to check a reverse proxy. The command
starts a short-lived login transaction, checks login options without submitting
credentials, reads a public dictionary, and checks health and the cache queue.
It allows up to 30 seconds for delivery. A disabled cache governance layer must
match the configuration. Unfinished or dead cache tasks still fail verification.
Treat a nonzero exit as a failed deployment. Inspect the callback registration
and task errors before retrying. Verification never clears or replays tasks.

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
