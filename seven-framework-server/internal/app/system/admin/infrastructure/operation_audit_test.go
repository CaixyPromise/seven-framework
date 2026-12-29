package infrastructure

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/system/admin/domain"
	adminfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/system/admin/facade"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
	"github.com/cloudwego/hertz/pkg/app"
)

type auditRecorder struct {
	t                      *testing.T
	checked, writes, async int
	unavailable, writeErr  bool
	last                   adminfacade.OperationLogEntry
}

func (a *auditRecorder) SaveLogAsync(context.Context, adminfacade.OperationLogEntry) { a.async++ }

func (a *auditRecorder) CheckAuditStorage(ctx context.Context) error {
	if _, ok := ctx.Deadline(); !ok {
		a.t.Fatal("unbounded storage check")
	}
	a.checked++
	if a.unavailable {
		return errors.New("unavailable")
	}
	return nil
}

func (a *auditRecorder) SaveLog(ctx context.Context, e adminfacade.OperationLogEntry) error {
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || e.AuditKey == "" {
		a.t.Fatal("missing identity or invalid audit context")
	}
	a.writes++
	a.last = e
	if a.writeErr {
		return errors.New("insert failed")
	}
	return nil
}

func TestRejectInvalidOperationLogBeforeInsert(t *testing.T) {
	repo := &Repository{}
	for _, entry := range []domain.OperationLog{{Status: 2}, {Status: -1}, {Status: 1, IsDeleted: 1}} {
		if err := repo.InsertOperationLog(t.Context(), &entry); err == nil || err.Error() != "invalid operation log" {
			t.Fatalf("status=%d deleted=%d: expected validation error, got %v", entry.Status, entry.IsDeleted, err)
		}
	}
}

func TestAuditAppendsOnlyFinalOutcome(t *testing.T) {
	for _, fail := range []bool{false, true} {
		sink := &auditRecorder{t: t, writeErr: fail}
		ctx, cancel := context.WithCancel(t.Context())
		c := app.NewContext(0)
		c.SetFullPath("/items/:id")
		c.Request.Header.SetMethod("POST")
		c.Request.SetRequestURI("/items/7?token=private")
		c.Request.SetBodyString("private")
		c.Request.Header.Set("Content-Type", "text/plain")
		calls, retries := 0, 0
		logger := NewOperationLogger(sink, config.RequestLoggingConfig{})
		logger.BindAuditRetry(func(ctx context.Context, e adminfacade.OperationLogEntry) (string, error) {
			retries++
			if ctx.Err() != nil || e.AuditKey != sink.last.AuditKey || e.Status != 1 || e.RequestURL != "/items/:id" || e.RequestParams != "" || e.ResponseResult != "" || e.ErrorMsg != "" {
				t.Fatal("unsafe or non-idempotent retry")
			}
			return "task", nil
		})
		logger.Wrap(adminfacade.OperationLogSpec{Operation: adminfacade.OperationTypeOther, IncludeParams: true}, func(_ context.Context, c *app.RequestContext) {
			calls++
			if sink.checked != 1 || sink.writes != 0 {
				t.Fatal("audit was written before the outcome")
			}
			cancel()
			c.SetStatusCode(201)
		})(ctx, c)
		cancel()
		if calls != 1 || sink.async != 0 || sink.writes != 1 || sink.last.Status != 1 || sink.last.RequestURL != "/items/7" || (retries == 1) != fail || c.Response.StatusCode() != 201 {
			t.Fatalf("fail=%v calls=%d writes=%d retries=%d", fail, calls, sink.writes, retries)
		}
	}
}

func TestAuditUnavailableBlocksAction(t *testing.T) {
	sink := &auditRecorder{t: t, unavailable: true}
	c := app.NewContext(0)
	c.Request.Header.SetMethod("POST")
	NewOperationLogger(sink, config.RequestLoggingConfig{}).Wrap(adminfacade.OperationLogSpec{}, func(context.Context, *app.RequestContext) { t.Fatal("unexpected side effect") })(t.Context(), c)
	if sink.writes != 0 || c.Response.StatusCode() != 503 {
		t.Fatalf("writes=%d status=%d", sink.writes, c.Response.StatusCode())
	}
}

func TestAuditPanicIsRecordedWithoutPanicContents(t *testing.T) {
	sink := &auditRecorder{t: t}
	c := app.NewContext(0)
	c.SetFullPath("/items/:id")
	c.Request.Header.SetMethod("DELETE")
	defer func() {
		if recover() != "private" || sink.writes != 1 || sink.last.Status != 0 || sink.last.ErrorMsg == "" || strings.Contains(sink.last.ErrorMsg, "private") {
			t.Fatal("panic must be recorded safely and propagated")
		}
	}()
	NewOperationLogger(sink, config.RequestLoggingConfig{}).Wrap(adminfacade.OperationLogSpec{}, func(context.Context, *app.RequestContext) { panic("private") })(t.Context(), c)
}

func TestAuditSelection(t *testing.T) {
	for _, tc := range []struct {
		method          string
		op              adminfacade.OperationTypeEnum
		query, critical bool
	}{
		{"GET", adminfacade.OperationTypeOther, false, false},
		{"GET", adminfacade.OperationTypeDataExport, false, true},
		{"POST", adminfacade.OperationTypeOther, true, false},
		{"POST", adminfacade.OperationTypeOther, false, true},
		{"POST", adminfacade.OperationTypeFileUpload, false, false},
		{"POST", adminfacade.OperationTypeUserLogin, false, true},
		{"PUT", adminfacade.OperationTypeRoleAssignPermission, false, true},
		{"DELETE", adminfacade.OperationTypeOther, false, true},
	} {
		if requiresAudit(adminfacade.OperationLogSpec{Operation: tc.op, QueryOnly: tc.query}, tc.method) != tc.critical {
			t.Errorf("unexpected path for %v", tc)
		}
	}
}

func TestOperationColumnBounds(t *testing.T) {
	if logField("七\x00"+strings.Repeat("文", 520), 512) != "七"+strings.Repeat("文", 511) || logField("x\xff", 2) != "x\uFFFD" {
		t.Fatal("field must fit database column as valid text")
	}
	if logPayload(strings.Repeat("文", 22000)) != `{"truncated":true}` {
		t.Fatal("JSON payload should not be split")
	}
}

type slowOperationStore struct {
	domain.OperationLogRepository
	started, release chan struct{}
	saved            atomic.Int32
}

func (s *slowOperationStore) InsertOperationLog(ctx context.Context, _ *domain.OperationLog) error {
	n := s.saved.Add(1)
	if n == 1 {
		close(s.started)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.release:
		return nil
	}
}

func TestOrdinaryQueueIsBoundedAndDrainsOnShutdown(t *testing.T) {
	db := &slowOperationStore{started: make(chan struct{}), release: make(chan struct{})}
	writer := NewAsyncOperationLogWriter(db)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	writer.Enqueue(ctx, domain.OperationLog{})
	select {
	case <-db.started:
	case <-ctx.Done():
		t.Fatal("writer did not start")
	}
	for range asyncOperationLogQueueSize + 1 {
		writer.Enqueue(ctx, domain.OperationLog{})
	}
	if db.saved.Load() != 1 || writer.lost.Load() != 1 {
		t.Error("full queue did not limit concurrent database writes")
	}
	close(db.release)
	if err := writer.Shutdown(ctx); err != nil || db.saved.Load() != asyncOperationLogQueueSize+1 {
		t.Fatalf("shutdown saved=%d err=%v", db.saved.Load(), err)
	}
	writer.Enqueue(ctx, domain.OperationLog{})
	if err := writer.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestOrdinaryQueueConcurrentShutdown(t *testing.T) {
	db := &slowOperationStore{started: make(chan struct{}), release: make(chan struct{})}
	close(db.release)
	w := NewAsyncOperationLogWriter(db)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 20 {
				w.Enqueue(t.Context(), domain.OperationLog{})
			}
		})
	}
	if err := w.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	group.Wait()
}

type panicOnceStore struct {
	domain.OperationLogRepository
	calls int
}

func (db *panicOnceStore) InsertOperationLog(context.Context, *domain.OperationLog) error {
	db.calls++
	if db.calls == 1 {
		panic("private")
	}
	return nil
}

func TestOrdinaryQueueContinuesAfterPanic(t *testing.T) {
	db := &panicOnceStore{}
	w := NewAsyncOperationLogWriter(db)
	w.Enqueue(t.Context(), domain.OperationLog{})
	w.Enqueue(t.Context(), domain.OperationLog{})
	if err := w.Shutdown(t.Context()); err != nil || db.calls != 2 || w.lost.Load() != 1 {
		t.Fatal("failed to isolate a single bad write")
	}
}

func TestOrdinaryQueueStopsWhenShutdownExpires(t *testing.T) {
	db := &slowOperationStore{started: make(chan struct{}), release: make(chan struct{})}
	w := NewAsyncOperationLogWriter(db)
	w.Enqueue(t.Context(), domain.OperationLog{})
	w.Enqueue(t.Context(), domain.OperationLog{})
	<-db.started
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(w.Shutdown(ctx), context.Canceled) {
		t.Fatal("shutdown did not report cancellation")
	}
	select {
	case <-w.done:
		if db.saved.Load() != 1 {
			t.Fatal("still writing after timeout")
		}
	case <-time.After(time.Second):
		t.Fatal("in-flight database write not canceled")
	}
}
