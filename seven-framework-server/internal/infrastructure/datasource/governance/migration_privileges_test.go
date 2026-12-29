package governance

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Check static DDL in both directions. Even DROP PROCEDURE IF EXISTS needs
// routine privileges on MySQL. Session settings and anonymous DO blocks are OK.
var privilegedDDL = regexp.MustCompile(`(?i)\b(?:` +
	`(?:CREATE|ALTER|DROP)\s+(?:OR\s+REPLACE\s+)?(?:DEFINER\s*=\s*\S+\s+)?(?:CONSTRAINT\s+)?(?:TRIGGER|PROCEDURE|FUNCTION|EXTENSION)|` +
	`(?:CREATE|DROP)\s+(?:(?:LOCAL|GLOBAL)\s+)?TEMP(?:ORARY)?\s+TABLE|INTO\s+TEMP(?:ORARY)?\s+|` +
	`SET\s+(?:@@\s*)?(?:GLOBAL|PERSIST(?:_ONLY)?)|RESET\s+PERSIST|ALTER\s+SYSTEM|INSTALL\s+(?:PLUGIN|COMPONENT))\b`)

func migrationPrivilegeViolation(source string) string {
	ddl := ddlTokens.ReplaceAllString(source, " ")
	if dg0NewForeignKeyDeclaration(ddl) {
		return "FOREIGN KEY or REFERENCES"
	}
	return privilegedDDL.FindString(ddl)
}

func TestDG0MigrationPrivileges(t *testing.T) {
	root := governanceRepositoryRoot(t)
	baseline, err := filepath.Glob(filepath.Join(root, "migrations", "postgres-baseline", "*.sql"))
	if err != nil || len(baseline) == 0 {
		t.Fatalf("read PostgreSQL clean-install baseline: files=%v err=%v", baseline, err)
	}
	for _, path := range append(dg0MigrationFiles(t, root), baseline...) {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if found := migrationPrivilegeViolation(string(source)); found != "" {
			t.Errorf("%s requires extra database privileges: %s", path, found)
		}
	}
	for _, sql := range []string{
		"CREATE TRIGGER check_row", "DROP PROCEDURE IF EXISTS guard", "CREATE OR REPLACE FUNCTION pg_temp.parse()",
		"CREATE TEMPORARY TABLE guard", "create /* check */ temp table guard", "SET @@global.sql_mode = ''",
		"SET PERSIST_ONLY max_connections = 200", "ALTER SYSTEM SET work_mem = '16MB'", "CREATE EXTENSION foo",
		"INSTALL PLUGIN foo", "CREATE TABLE child (parent_id bigint REFERENCES parent)",
	} {
		if migrationPrivilegeViolation(sql) == "" {
			t.Errorf("missed %s", sql)
		}
	}
	if found := migrationPrivilegeViolation(`
		-- SET GLOBAL max_connections = 20
		/* CREATE FUNCTION ignored() */
		DO $$ BEGIN RAISE NOTICE 'don''t CREATE TRIGGER'; END $$;
		SET SESSION sql_mode = 'STRICT_TRANS_TABLES';
		PREPARE stmt FROM 'ALTER TABLE child DROP FOREIGN KEY fk_child';
		COMMENT ON TABLE child IS 'REFERENCES parent(id)';
	`); found != "" {
		t.Errorf("unexpected privilege requirement: %s", found)
	}
}
