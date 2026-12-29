package smoke

import (
	"bytes"
	"database/sql"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/governance"
	"github.com/alicebob/miniredis/v2"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Both smoke targets use a fresh local instance
// for each engine. Never read developer DSNs, .local settings or credentials.
func TestSmoke(t *testing.T) {
	engine, enabled := os.LookupEnv("SEVEN_SMOKE_DB")
	if !enabled {
		t.Skip("run make smoke-test")
	}
	engines := []string{engine}
	switch engine {
	case "all":
		engines = []string{"mysql", "postgres"}
	case "mysql", "postgres":
	default:
		t.Fatal("SMOKE_DB must be all, mysql or postgres")
	}

	root, err := filepath.Abs("../..")
	check(t, err)
	bin := t.TempDir()
	release := os.Getenv("SEVEN_SMOKE_RELEASE_DIR")
	server := bin + "/server"
	if release == "" {
		const info = "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/buildinfo"
		flags := "-X " + info + ".Version=0.0.0-smoke -X " + info + ".Commit=abcd1234"
		run(t, exec.Command("go", "build", "-ldflags", flags, "-o", server, "../../cmd/seven-framework-server"))
		run(t, exec.Command("go", "build", "-o", bin+"/doctor", "../../cmd/doctor"))
		run(t, exec.Command("go", "test", "-c", "-o", bin+"/history", "../../internal/infrastructure/datasource/governance"))
	} else {
		server = filepath.Join(release, "bin", "seven-framework-server")
		t.Log("testing extracted release", server)
	}

	identity := strings.TrimSpace(string(run(t, exec.Command(server, "version"))))
	if release == "" && !strings.Contains(identity, " version=0.0.0-smoke commit=abcd1234 ") {
		t.Fatalf("missing injected build identity: %s", identity)
	}
	for _, driver := range engines {
		t.Run(driver, func(t *testing.T) {
			// Unix socket paths have a short length limit on macOS.
			dir, err := os.MkdirTemp("/tmp", "seven-smoke-")
			check(t, err)
			t.Cleanup(func() { check(t, os.RemoveAll(dir)) })
			db, dsn := database(t, dir, driver)
			if driver == "mysql" {
				_, err = db.Exec("CREATE USER 'smokeapp'@'localhost'")
			} else {
				_, err = db.Exec("CREATE ROLE smokeapp LOGIN")
			}
			check(t, err)
			createDatabase(t, db, dir, driver, "seven_smoke")
			cache := miniredis.RunT(t)
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			check(t, err)
			addr := listener.Addr().String()
			_, port, err := net.SplitHostPort(addr)
			check(t, err)
			t.Cleanup(func() { listener.Close() })
			init := isolated(dir, root+"/../scripts/dev/init-local.sh", "--"+driver+"-dsn", dsn("seven_smoke"),
				"--redis-addr", cache.Addr(), "--server-port", port)
			init.Env = append(init.Env, "SEVEN_FRAMEWORK_LOCAL_DIR="+dir)
			run(t, init)
			// Exercise both the generated dev origin and a deployment-specific port.
			origin := "http://127.0.0.1:5177"
			if driver == "postgres" {
				path := filepath.Join(dir, "configs", "application.yaml")
				contents, err := os.ReadFile(path)
				check(t, err)
				contents = bytes.ReplaceAll(contents, []byte(origin), []byte("http://"+addr))
				check(t, os.WriteFile(path, contents, 0600))
				origin = "http://" + addr
			}
			// An extracted server must discover its own home and migrations.
			args := []string{"serve", "--config-dir", dir + "/configs"}
			if release == "" {
				verifyMigrations(t, db, dir, root, bin, driver, dsn)
				args = append(args, "--home", dir, "--migrations-dir", root+"/migrations")
			}
			check(t, listener.Close())
			if release == "" {
				t.Log(string(run(t, isolated(dir, bin+"/doctor", dir+"/configs"))))
			}
			start(t, isolated(dir, server, args...), "tcp", addr)
			verifyAccounts(t, "http://"+addr+"/api", origin, identity, driver, dsn("seven_smoke"))
			verifyOAuthStorage(t, driver, dsn("seven_smoke"))
			verifyMailStorage(t, driver, dsn("seven_smoke"))
			verifyBusinessTasks(t, driver, dsn("seven_smoke"))
			t.Log(string(run(t, isolated(dir, server, "verify", "--config-dir", dir+"/configs"))))
		})
	}
}

func verifyMigrations(t *testing.T, db *sql.DB, dir, root, bin, driver string, dsn func(string) string) {
	plan, err := governance.MigrationPlanFor(driver)
	check(t, err)
	for _, mode := range []string{"clean", "upgrade", "forward-recovery"} {
		t.Log("migration", mode)
		createDatabase(t, db, dir, driver, plan.DatabaseName)
		cmd := isolated(dir, bin+"/history", "-test.run=^TestDG1MigrationHistory$", "-test.timeout=5m", "-test.v")
		cmd.Dir = root + "/internal/infrastructure/datasource/governance"
		prefix := "DATASOURCE_" + strings.ToUpper(driver)
		cmd.Env = append(cmd.Env, "DG1_DATABASE_GOVERNANCE_ACCEPTANCE="+mode, "DG1_DATABASE_GOVERNANCE_CONFIG_DIR="+dir+"/configs",
			"DATASOURCE_DRIVER="+driver, prefix+"_ENABLED=true", prefix+"_DSN="+dsn(plan.DatabaseName))
		output := run(t, cmd)
		if !bytes.Contains(output, []byte("--- PASS: TestDG1MigrationHistory (")) {
			t.Fatalf("migration test did not run: %s", output)
		}
		_, err = db.Exec("DROP DATABASE " + plan.DatabaseName)
		check(t, err)
	}
}

// Only the fixture administrator provisions databases. All migrations, the
// server and the business probes connect as the restricted application role.
func createDatabase(t *testing.T, admin *sql.DB, dir, driver, name string) {
	t.Helper()
	_, err := admin.Exec("CREATE DATABASE " + name)
	check(t, err)
	if driver == "mysql" {
		_, err = admin.Exec("GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, DROP, ALTER, INDEX ON `" +
			strings.ReplaceAll(name, "_", `\_`) + "`.* TO 'smokeapp'@'localhost'")
		check(t, err)
		return
	}
	_, err = admin.Exec("REVOKE TEMPORARY ON DATABASE " + name + " FROM PUBLIC")
	check(t, err)
	db, err := sql.Open("pgx", postgresDSN(dir, name, "smoke"))
	check(t, err)
	defer db.Close()
	_, err = db.Exec("GRANT USAGE, CREATE ON SCHEMA public TO smokeapp")
	check(t, err)
}

func postgresDSN(dir, name, user string) string {
	return "host=" + dir + " port=5432 user=" + user + " dbname=" + name + " sslmode=disable"
}

// Every database listens exclusively on a socket inside the private directory.
func database(t *testing.T, dir, driver string) (*sql.DB, func(string) string) {
	var dsn func(string) string
	var db *sql.DB
	var err error
	if driver == "mysql" {
		socket := dir + "/mysql.sock"
		args := []string{"--no-defaults", "--datadir=" + dir + "/data", "--skip-networking", "--mysqlx=0",
			"--socket=" + socket, "--pid-file=" + dir + "/mysql.pid", "--secure-file-priv=NULL"}
		run(t, isolated(dir, "mysqld", append(args, "--initialize-insecure")...))
		start(t, isolated(dir, "mysqld", args...), "unix", socket)
		dsn = func(name string) string {
			return "smokeapp@unix(" + socket + ")/" + name + "?parseTime=true&multiStatements=true&loc=Local"
		}
		db, err = sql.Open("mysql", "root@unix("+socket+")/mysql")
	} else {
		run(t, isolated(dir, "initdb", "-D", dir+"/data", "-U", "smoke", "-A", "trust", "--no-locale", "-E", "UTF8"))
		start(t, isolated(dir, "postgres", "-D", dir+"/data", "-k", dir, "-p", "5432",
			"-c", "listen_addresses=", "-c", "unix_socket_permissions=0700"), "unix", dir+"/.s.PGSQL.5432")
		dsn = func(name string) string { return postgresDSN(dir, name, "smokeapp") }
		db, err = sql.Open("pgx", postgresDSN(dir, "postgres", "smoke"))
	}
	check(t, err)
	t.Cleanup(func() { db.Close() })
	// A socket may be present while the server is still starting.
	deadline := time.Now().Add(10 * time.Second)
	for {
		if err := db.PingContext(t.Context()); err == nil {
			return db, dsn
		} else if time.Now().After(deadline) {
			t.Fatalf("%s not ready: %v", driver, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func isolated(dir, name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "LC_ALL=C", "PATH=" + os.Getenv("PATH")}
	return cmd
}

func run(t *testing.T, cmd *exec.Cmd) []byte {
	t.Helper()
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", cmd.Path, err, output)
	}
	return output
}

func start(t *testing.T, cmd *exec.Cmd, network, addr string) {
	t.Helper()
	var startup bytes.Buffer
	if network == "unix" {
		cmd.Stderr = &startup
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v (check the database binaries on PATH)", cmd.Path, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	timeout := time.After(45 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("%s exited before startup: %v\n%s", cmd.Path, err, startup.String())
		case <-timeout:
			t.Fatalf("%s did not start within 45 seconds", cmd.Path)
		case <-time.After(100 * time.Millisecond):
			conn, err := net.DialTimeout(network, addr, time.Second)
			if err == nil {
				conn.Close()
				return
			}
		}
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
