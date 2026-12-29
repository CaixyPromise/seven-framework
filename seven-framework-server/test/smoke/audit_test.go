package smoke

import (
	"strings"
	"testing"

	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xcontext"
	"github.com/jmoiron/sqlx"
)

func smokeAuditDB(t *testing.T, driver, dsn string) store.SQLX {
	t.Helper()
	nameQuery := "SELECT DATABASE()"
	if driver == "postgres" {
		driver, nameQuery = "pgx", "SELECT current_database()"
	}
	db, err := sqlx.Open(driver, dsn)
	check(t, err)
	t.Cleanup(func() { db.Close() })
	var name string
	check(t, db.GetContext(t.Context(), &name, nameQuery))
	if name != "seven_smoke" {
		t.Fatal("audit fault injection requires the disposable smoke database")
	}
	return store.MustNewPostgresRenderer([]string{"userAccount", "userId", "userAgent", "traceId", "requestUrl", "requestParams", "responseResult", "errorMsg"}).Executor(t.Context(), db)
}

// Hide only the smoke audit table. A rejected request must have no side effects.
func (s session) verifyAuditUnavailable(create fields) {
	ctx := s.t.Context()
	_, err := s.audit.ExecContext(ctx, "ALTER TABLE sys_operation_log RENAME TO smoke_hidden_log")
	check(s.t, err)
	defer func() {
		_, err := s.audit.ExecContext(ctx, "ALTER TABLE smoke_hidden_log RENAME TO sys_operation_log")
		check(s.t, err)
	}()
	s.call("/user/list/page", fields{})
	s.expect("/user/create", create, apperrors.CodeServiceUnavailable, nil)
	var count int
	check(s.t, s.audit.QueryRowxContext(ctx, s.audit.Rebind("SELECT COUNT(*) FROM sys_user WHERE userAccount=?"), create["username"]).Scan(&count))
	if count != 0 {
		s.t.Fatal("user created while critical audit was unavailable")
	}
	s.t.Log("unavailable audit storage allowed ordinary queries and blocked user creation")
}

// A separate connection must see one finalized audit row immediately, without polling.
func (s session) audited(path string, payload fields, code int, headers map[string]string) fields {
	s.t.Helper()
	if headers == nil {
		headers = make(map[string]string)
	}
	trace := xcontext.NewTraceID()
	headers[xcontext.TraceIDHeader] = trace
	result := s.expect(path, payload, code, headers)
	query := s.audit.Rebind(`SELECT COUNT(*) OVER (), status, requestUrl,
		CONCAT_WS(' ', requestParams, responseResult, errorMsg) FROM sys_operation_log WHERE traceId=?`)
	var count, status int
	var url, details string
	check(s.t, s.audit.QueryRowxContext(s.t.Context(), query, trace).Scan(&count, &status, &url, &details))
	want := 0
	if code == 0 {
		want = 1
	}
	if count != 1 || status != want || !strings.HasSuffix(url, path) {
		s.t.Fatalf("%s: expected one audit with status %d, got count=%d status=%d", path, want, count, status)
	}
	password, _ := payload["password"].(string)
	for _, secret := range []string{s.token, password, headers["Proof-Token"]} {
		if secret != "" && strings.Contains(url+details, secret) {
			s.t.Fatalf("%s: secret in audit", path)
		}
	}
	return result
}

// Let the initial write succeed but fail both completion attempts for one
// request. The handler's result must stand and the original audit must survive.
func (s session) verifyPendingAudit(password string) {
	ctx := s.t.Context()
	const trace = "cdab0000000000000000000000000001"
	_, err := s.audit.ExecContext(ctx, s.audit.Rebind(`ALTER TABLE sys_operation_log ADD CONSTRAINT smoke_pending_only CHECK (status=2 OR traceId<>'`+trace+`')`))
	check(s.t, err)
	defer func() {
		_, err := s.audit.ExecContext(ctx, "ALTER TABLE sys_operation_log DROP CONSTRAINT smoke_pending_only")
		check(s.t, err)
	}()
	s.expect("/user/create", fields{"username": "smokeaudit", "nickname": "Audit", "password": password, "userGender": 2}, 0,
		map[string]string{xcontext.TraceIDHeader: trace, "User-Agent": strings.Repeat("a", 900)})
	var count int
	check(s.t, s.audit.QueryRowxContext(ctx, s.audit.Rebind(`SELECT COUNT(*) FROM sys_operation_log
        WHERE traceId=? AND status=2 AND userId IS NOT NULL AND requestUrl LIKE '%/user/create'
        AND requestParams IS NULL AND responseResult IS NULL AND CHAR_LENGTH(userAgent)=512`), trace).Scan(&count))
	if count != 1 {
		s.t.Fatal("pending audit lost its actor, route or safe metadata")
	}
	check(s.t, s.audit.QueryRowxContext(ctx, s.audit.Rebind("SELECT COUNT(*) FROM sys_user WHERE userAccount='smokeaudit'")).Scan(&count))
	if count != 1 {
		s.t.Fatal("business outcome changed after audit completion failed")
	}
	s.t.Log("failed result updates preserved a pending audit and the completed operation")
}
