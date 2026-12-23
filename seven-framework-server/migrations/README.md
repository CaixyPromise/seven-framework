# Migrations

`seven-framework-server` uses `goose` for schema migrations.

Rules for this directory:

- One table set has one migration owner. Do not let Java Liquibase and Go goose
  both mutate the same table set.
- Use SQL migrations by default. Only use Go migrations when SQL is genuinely
  insufficient.
- Baseline existing schemas before handing migration ownership to Go.
- Keep migration directories separated by driver.

Directory layout:

- `migrations/mysql`
- `migrations/postgres`

## SSO Provider v1

The SSO Provider v1 migrations create the OIDC runtime tables and seed the
SSO client admin menu/permissions. The schema intentionally uses camelCase
column names to match the Go sqlx mappings.

Common commands:

```bash
make migrate-status
make migrate-up
make migrate-down
make migrate-create NAME=add_sso_client
go run ./cmd/migrate inspect
go run ./cmd/migrate bootstrap
```

Bootstrap config:

```yaml
datasource:
  bootstrap:
    enabled: false
    mode: manual # manual | startup | both
    migrationsDir: ""
    versionTable: goose_db_version
    changeOwner: goose
    baselineVersion: ""
    allowLegacySync: false
```

Behavior:

- `inspect` only detects schema state and prints the recommended action.
- `bootstrap` applies the schema-state orchestrator:
  - `EMPTY_SCHEMA`: requires `baselineVersion`, runs `up-to` then `up`
  - `MANAGED_SCHEMA`: runs `up`
  - `LEGACY_UNMANAGED_SCHEMA`: requires `allowLegacySync=true`, writes baseline version records, then runs `up`
- Startup auto-bootstrap is disabled by default and only runs when
  `datasource.bootstrap.enabled=true` and `mode=startup|both`.

## Upgrading user credentials

Apply migration `20260811100000_user_credential_scope` with the normal Goose
upgrade for the configured driver. Leave the historical migrations and the
per-user unique index intact. Passwords and TOTP each have one PRIMARY slot
per user. Passkeys and all other keys keep their global uniqueness within
each credential type and deletion state.

The MySQL migration uses functional index parts (MySQL 8.0.13 or later).
PostgreSQL also converts `sys_user."userGender"` from boolean to smallint
to preserve 0 and 1 and support 2. Allow for a table rewrite and an exclusive
lock on existing PostgreSQL installations.

Once two users share a PRIMARY slot, the previous global index cannot be
restored. Down fails safely in that case. Keep the new schema and fix forward.
Even on an empty database, Down retains the numeric gender column to avoid
losing values.
