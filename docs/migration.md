# Database Migration

Seven Framework maintains parallel migration histories for MySQL and PostgreSQL. It uses Goose and protects the configured version table, baselines, forward-only migrations, and database-name safety checks already present in the service.

## Create a change

From the repository root, run `make db-new NAME=create_project`. This uses
the server's `migrate-create` target and needs no running database or config.
It creates two files with one UTC version. Use a unique lower snake_case name.
Replace the commented examples and TODO markers with the change, explain
rollback limits and register new tables in
`seven-framework-server/migrations/governance/future_table_registry.csv`.
Run `make db-check` and `make smoke-test` before merging. Leave the PostgreSQL
clean-install baseline and existing migrations unchanged.

## Initialize and inspect

Create an empty database first. Use a dedicated account for that database.

- MySQL 8 requires only `SELECT`, `INSERT`, `UPDATE`, `DELETE`, `CREATE`, `DROP`, `ALTER` and `INDEX` on the target database.
- PostgreSQL 18 requires `CONNECT` on the database and `USAGE` and `CREATE` on the `public` schema. Use the same role for subsequent migrations so it owns the objects it changes.

The smoke tests use these permissions for both the migration history and the application. They run with PostgreSQL temporary objects disabled and without MySQL routine, trigger, foreign key or temporary table privileges.

Configure exactly one datasource and run:

```bash
seven-framework-server migrate --home /opt/seven-framework inspect
seven-framework-server migrate --home /opt/seven-framework bootstrap
seven-framework-server migrate --home /opt/seven-framework status
```

Bootstrap must be explicitly enabled in `datasource.bootstrap` and should first be exercised against a disposable database. For an empty database, follow the inspection recommendation. For an existing database, record the current version before upgrading.

## Upgrade and rollback

```bash
seven-framework-server migrate --home /opt/seven-framework up
seven-framework-server migrate --home /opt/seven-framework version
seven-framework-server migrate --home /opt/seven-framework down
```

Some migrations are intentionally forward-only and reject destructive `down` execution. That rejection is part of the compatibility contract. Never force a version-table value or bypass a database-name guard to make a migration appear successful.

## Verification

Test both clean initialization and upgrade from the supported prior version in dedicated MySQL and PostgreSQL databases. Validate the exact connected database name before reset, inspect key tables and indexes afterward, and keep development and production DSNs out of test commands and logs.
