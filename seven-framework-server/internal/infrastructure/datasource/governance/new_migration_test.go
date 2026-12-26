package governance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDG0NewMigrationPair(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "migrations")
	for _, name := range []string{"mysql", "postgres", "governance"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"table_registry.csv", "future_table_registry.csv"} {
		data, err := os.ReadFile(filepath.Join(governanceRepositoryRoot(t), "migrations", "governance", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "governance", name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(governanceRepositoryRoot(t), "..", "scripts", "dev", "new-migration.sh")
	generate := func(name string) error {
		cmd := exec.Command("bash", script, dir)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "NAME=" + name}
		return cmd.Run()
	}
	if err := generate("create_project"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"create_project", "../escape", "bad-name", ""} {
		if generate(name) == nil {
			t.Errorf("accepted duplicate or invalid name %q", name)
		}
	}
	files := dg0MigrationFiles(t, root)
	if len(files) != 2 || filepath.Base(files[0]) != filepath.Base(files[1]) || !strings.HasSuffix(files[0], "_create_project.sql") {
		t.Fatalf("unexpected files %v", files)
	}
	violations, err := dg0FutureMigrationViolations(root)
	if err != nil || len(violations) != 2 || !strings.Contains(violations[0], "unfinished") {
		t.Fatalf("unfinished templates must fail db-check: %v %v", violations, err)
	}
}
