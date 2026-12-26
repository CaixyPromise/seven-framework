#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C
name="${NAME:-}"
if [[ ! "$name" =~ ^[a-z][a-z0-9]*(_[a-z0-9]+)*$ ]]; then
  echo 'Use a lower snake_case name, e.g. make db-new NAME=create_project' >&2
  exit 2
fi
cd "$1"
version="$(date -u +%Y%m%d%H%M%S)"
file="${version}_${name}.sql"
# Serialize generators and never truncate a migration already on disk.
mkdir .db-new.lock || { echo "Another migration is being generated." >&2; exit 1; }
trap 'rmdir .db-new.lock' EXIT
shopt -s nullglob
for previous in {mysql,postgres}/[0-9]*_*.sql; do
  base="${previous##*/}"
  if [[ "${base%%_*}" == "$version" || "${base%%_*}" > "$version" || "${base#*_}" == "$name.sql" ]]; then
    echo "Conflicting migration: $previous. Check the name and UTC clock or retry in a second." >&2
    exit 1
  fi
done

set -C
write_template() {
  echo '-- +goose Up'
  echo '-- TODO(db-new): replace this example with your migration. Register new tables in governance/future_table_registry.csv.'
  if [[ "$1" == mysql ]]; then
    cat <<'MYSQL'
-- CREATE TABLE example_item (
--   itemId BIGINT NOT NULL PRIMARY KEY COMMENT 'Item ID'
-- ) ENGINE=InnoDB COMMENT='Example items';
MYSQL
  else
    cat <<'POSTGRES'
-- CREATE TABLE "public"."example_item" ("itemId" bigint NOT NULL PRIMARY KEY);
-- COMMENT ON TABLE "public"."example_item" IS 'Example items';
-- COMMENT ON COLUMN "public"."example_item"."itemId" IS 'Item ID';
POSTGRES
  fi
  echo
  echo '-- +goose Down'
  echo '-- Write a data-preserving rollback or document why a forward fix is required.'
}

write_template mysql >"mysql/$file"
if ! write_template postgres >"postgres/$file"; then
  rm -f "mysql/$file"
  exit 1
fi
printf 'Created %s\n' "mysql/$file" "postgres/$file"
echo 'Complete both files, then run make db-check.'
