package smoke

import (
	"strings"
	"testing"
	"time"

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
	return store.MustNewPostgresRenderer([]string{
		"userAccount", "userId", "userAgent", "traceId", "requestUrl", "requestParams", "responseResult", "errorMsg",
		"operationType", "isAudit", "auditKey", "eventType",
	}).Executor(t.Context(), db)
}

func (s session) auditCount(query string, args ...any) int {
	s.t.Helper()
	var n int
	check(s.t, s.audit.QueryRowxContext(s.t.Context(), s.audit.Rebind(query), args...).Scan(&n))
	return n
}

const unavailableTrace = "cdab0000000000000000000000000003"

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
	s.expect("/user/create", create, apperrors.CodeServiceUnavailable, map[string]string{xcontext.TraceIDHeader: unavailableTrace})
	if s.auditCount("SELECT COUNT(*) FROM sys_user WHERE userAccount=?", create["username"]) != 0 {
		s.t.Fatal("user created while critical audit was unavailable")
	}
	s.t.Log("unavailable audit storage allowed ordinary queries and blocked user creation")
}

// A separate connection must see one final audit row immediately, without polling.
func (s session) audited(path string, payload fields, code int, headers map[string]string) fields {
	s.t.Helper()
	if headers == nil {
		headers = make(map[string]string)
	}
	trace := headers[xcontext.TraceIDHeader]
	if trace == "" {
		trace = xcontext.NewTraceID()
		headers[xcontext.TraceIDHeader] = trace
	}
	result := s.expect(path, payload, code, headers)
	query := s.audit.Rebind(`SELECT COUNT(*) OVER (), status, requestUrl, isAudit, auditKey,
		CONCAT_WS(' ', requestParams, responseResult, errorMsg) FROM sys_operation_log WHERE traceId=?`)
	var count, status int
	var isAudit bool
	var url, key, details string
	check(s.t, s.audit.QueryRowxContext(s.t.Context(), query, trace).Scan(&count, &status, &url, &isAudit, &key, &details))
	if !isAudit || key == "" || key == trace {
		s.t.Fatalf("%s: expected a protected audit with an independent key", path)
	}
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

// Reject only the successful audit INSERT, leaving failure reporting available.
func (s session) verifyAuditRollback(create fields) {
	ctx := s.t.Context()
	const trace = "cdab0000000000000000000000000001"
	_, err := s.audit.ExecContext(ctx, s.audit.Rebind(`ALTER TABLE sys_operation_log ADD CONSTRAINT smoke_reject_success CHECK (status<>1 OR traceId<>'`+trace+`')`))
	check(s.t, err)
	defer func() {
		_, err := s.audit.ExecContext(ctx, "ALTER TABLE sys_operation_log DROP CONSTRAINT smoke_reject_success")
		check(s.t, err)
	}()
	const credentials = "SELECT COUNT(*) FROM sys_user_credential"
	before := s.auditCount(credentials)
	s.audited("/user/create", create, apperrors.CodeServiceUnavailable, map[string]string{xcontext.TraceIDHeader: trace})
	if s.auditCount("SELECT COUNT(*) FROM sys_user WHERE userAccount=?", create["username"]) != 0 || s.auditCount(credentials) != before {
		s.t.Fatal("user or credential committed without a successful audit")
	}
	s.t.Log("rejected success audit rolled back user and credentials and appended one failure")
}

func (s session) verifyAuditedCreation(create fields) {
	trace := xcontext.NewTraceID()
	headers := map[string]string{xcontext.TraceIDHeader: trace, "User-Agent": strings.Repeat("a", 900)}
	s.audited("/user/create", create, 0, headers)
	if s.auditCount(`SELECT COUNT(*) FROM sys_operation_log WHERE traceId=? AND userId IS NOT NULL AND CHAR_LENGTH(userAgent)=512`, trace) != 1 {
		s.t.Fatal("audit lost its actor or bounded user agent")
	}
	// A repeated client trace is not an audit key. Both requests must survive.
	s.expect("/user/create", create, apperrors.CodeParamsError, headers)
	for _, test := range []struct{ query, reason string }{
		{"UPDATE sys_operation_log SET status=0 WHERE traceId=? AND status=1", "Operation logs cannot be updated"},
		{"DELETE FROM sys_operation_log WHERE traceId=?", "Audit records cannot be deleted"},
		{"INSERT INTO sys_operation_log (operationType, traceId, status, isAudit) VALUES ('OTHER', ?, 2, FALSE)", "Invalid operation log"},
		{`INSERT INTO sys_operation_log (operationType, status, isAudit, auditKey)
		 SELECT operationType, status, isAudit, auditKey FROM sys_operation_log WHERE traceId=? AND status=1`, "uk_operation_log_audit_key"},
	} {
		if _, err := s.audit.ExecContext(s.t.Context(), s.audit.Rebind(test.query), trace); err == nil || !strings.Contains(err.Error(), test.reason) {
			s.t.Fatalf("expected %q, got %v", test.reason, err)
		}
	}
	ordinary := xcontext.NewTraceID()
	s.expect("/user/list/page", fields{}, 0, map[string]string{xcontext.TraceIDHeader: ordinary})
	deadline := time.Now().Add(3 * time.Second)
	for s.auditCount("SELECT COUNT(*) FROM sys_operation_log WHERE traceId=? AND NOT isAudit AND auditKey IS NULL", ordinary) != 1 {
		if time.Now().After(deadline) {
			s.t.Fatal("ordinary query log was not written")
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.call("/admin/logs/operation/deleteByTimeRange?startTime=2000-01-01&endTime=2099-01-01", fields{})
	if s.auditCount("SELECT COUNT(*) FROM sys_operation_log WHERE traceId=?", ordinary) != 0 {
		s.t.Fatal("cleanup did not remove ordinary log")
	}
	var total, keys, outcomes int
	query := s.audit.Rebind(`SELECT COUNT(*), COUNT(DISTINCT auditKey), COUNT(DISTINCT status)
		FROM sys_operation_log WHERE traceId=? AND isAudit`)
	check(s.t, s.audit.QueryRowxContext(s.t.Context(), query, trace).Scan(&total, &keys, &outcomes))
	if total != 2 || keys != 2 || outcomes != 2 {
		s.t.Fatal("expected one success and one failure with distinct audit keys after cleanup")
	}
	s.t.Log("audit update, deletion, invalid status and duplicate key rejected; ordinary cleanup verified")
}

// The cleanup handler already has an outcome. A failed audit insert must
// retry just the event, through the application's real scheduler.
func (s session) verifyAuditRecovery() {
	ctx := s.t.Context()
	for _, days := range []string{"0", "invalid", "36501"} {
		s.expect("/admin/logs/operation/clean?days="+days, fields{}, apperrors.CodeParamsError, nil)
	}
	const trace = "cdab0000000000000000000000000002"
	_, err := s.audit.ExecContext(ctx, s.audit.Rebind("ALTER TABLE sys_operation_log ADD CONSTRAINT smoke_reject_final CHECK (traceId<>'"+trace+"')"))
	check(s.t, err)
	s.expect("/admin/logs/operation/clean?days=30", fields{}, 0, map[string]string{xcontext.TraceIDHeader: trace})
	const count = "SELECT COUNT(*) FROM sys_operation_log WHERE traceId=?"
	if s.auditCount(count, trace) != 0 {
		s.t.Fatal("unexpected audit before recovery")
	}
	_, err = s.audit.ExecContext(ctx, "ALTER TABLE sys_operation_log DROP CONSTRAINT smoke_reject_final")
	check(s.t, err)
	const done = "SELECT COUNT(*) FROM sys_outbox_event WHERE eventType='admin.audit.append' AND status='DONE'"
	deadline := time.Now().Add(15 * time.Second)
	for s.auditCount(done) != 2 {
		if time.Now().After(deadline) {
			s.t.Fatal("audit retry did not complete")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if s.auditCount(count+" AND status=0 AND isAudit", unavailableTrace) != 1 {
		s.t.Fatal("expected one failed audit for the blocked request after recovery")
	}
	if s.auditCount(count, trace) != 1 || s.auditCount(count+" AND status=1 AND isAudit AND auditKey IS NOT NULL AND requestParams IS NULL AND responseResult IS NULL", trace) != 1 {
		s.t.Fatal("expected exactly one audit summary after recovery")
	}
	s.t.Log("durable audit retry appended one success and one refusal after recovery")
}
