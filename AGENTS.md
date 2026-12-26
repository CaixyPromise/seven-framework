# Seven Framework contributor guide

Work from the repository root. Read CONTRIBUTING.md and keep changes focused.
The Go service lives in seven-framework-server and the web app in seven-framework-web.

## Architecture

- Keep HTTP handlers thin. Orchestrate use cases and transactions in application,
  put business rules in domain and database access in infrastructure.
- Use another module's public facade for cross-module operations.
- Preserve authorization, user and organization boundaries. Never commit local
  configuration, credentials, test accounts or database dumps.

## Database changes

- Start with `make db-new NAME=create_project` and complete both SQL templates.
- Add matching Goose migrations with the same version and name in
  seven-framework-server/migrations/mysql and migrations/postgres.
  Leave published migrations and baselines intact.
- Use lower snake_case table names, camelCase columns and bounded IDs.
  Quote camelCase identifiers on PostgreSQL. Keep foreign keys out of new DDL.
- Register new tables by unqualified name in migrations/governance/future_table_registry.csv
  with their batch, owner, migration version and contract.
- Include non-empty table and column comments. In the Up section use a MySQL
  table COMMENT option and PostgreSQL COMMENT ON TABLE with a matching schema.
  See seven-framework-server/migrations/governance/README.md for examples.
- Preserve existing rows when upgrading. Document rollback limits and keep
  forward-only checks and isolated database guards in place.

## Verification

- Keep the source minimum in go.mod and go.work aligned. Pin CI and release
  patches in .github/go-version. Test a lower minimum with that actual compiler
  and scan its dependencies using the release toolchain before changing it.
- Run `make db-check` for SQL changes. It checks migration rules without a database.
- Run `make smoke-test` after changing migrations, startup, users, roles,
  credentials or login. It tests fresh installation, upgrade, recovery and
  two independent password logins, grants and revocation on MySQL and PostgreSQL.
- For packaging changes run `make release` and `make release-test` on the target platform.
- Use `make smoke-test SMOKE_DB=mysql` or `make smoke-test SMOKE_DB=postgres`
  for a quick local iteration. Report which engine was actually tested.
- Run as a non-root user on macOS or Linux with Go, Bash, OpenSSL and the
  selected server binaries on PATH (MySQL 8 mysqld or PostgreSQL 18 initdb and
  postgres). The test creates private temporary databases, keys and an
  in-memory Redis instance. No running database, web app or local config is needed.
- Before submission run `make web-install` and `make check`. Add focused Go tests
  and run `go test -race` on affected packages as described in CONTRIBUTING.md.
  Report skipped checks separately from passing checks.
