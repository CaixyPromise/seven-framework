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
	t                        *testing.T
	started, finished, async int
	failures                 int
	last                     adminfacade.OperationLogEntry
}

func (a *auditRecorder) SaveLogAsync(context.Context, adminfacade.OperationLogEntry) { a.async++ }

func (a *auditRecorder) BeginAudit(ctx context.Context, e adminfacade.OperationLogEntry) (int64, error) {
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || e.Status != domain.OperationPending || e.RequestURL != "/items/:id" || e.MethodName != e.RequestURL || e.RequestParams != "" {
		a.t.Fatal("unsafe or unbounded pre-write")
	}
	a.started++
	return 42, nil
}

func (a *auditRecorder) FinishAudit(ctx context.Context, id int64, e adminfacade.OperationLogEntry) error {
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || id != 42 {
		a.t.Fatal("invalid completion context or ID")
	}
	a.finished++
	if a.finished <= a.failures {
		return errors.New("unavailable")
	}
	a.last = e
	return nil
}

func TestAuditBeforeActionAndBoundedCompletion(t *testing.T) {
	for _, failures := range []int{0, 1, 2} {
		sink := &auditRecorder{t: t, failures: failures}
		request, cancel := context.WithCancel(t.Context())
		c := app.NewContext(0)
		c.SetFullPath("/items/:id")
		c.Request.Header.SetMethod("POST")
		c.Request.SetRequestURI("/items/7?token=private")
		calls := 0
		logger := NewOperationLogger(sink, config.RequestLoggingConfig{})
		logger.Wrap(adminfacade.OperationLogSpec{Operation: adminfacade.OperationTypeOther, IncludeParams: true}, func(_ context.Context, c *app.RequestContext) {
			calls++
			if sink.started != 1 {
				t.Fatal("action started without audit")
			}
			cancel()
			c.SetStatusCode(201)
		})(request, c)
		cancel()
		if calls != 1 || sink.async != 0 || sink.finished != min(failures+1, 2) || c.Response.StatusCode() != 201 {
			t.Fatalf("failures=%d handler=%d updates=%d async=%d", failures, calls, sink.finished, sink.async)
		}
		if failures < 2 && (sink.last.Status != 1 || sink.last.RequestURL != "/items/7" || strings.Contains(sink.last.RequestParams, "private")) {
			t.Fatal("lost result or leaked query")
		}
	}
}

func TestAuditPanicIsRecordedWithoutPanicContents(t *testing.T) {
	sink := &auditRecorder{t: t}
	c := app.NewContext(0)
	c.SetFullPath("/items/:id")
	c.Request.Header.SetMethod("DELETE")
	defer func() {
		if recover() != "private" || sink.finished != 1 || sink.last.Status != 0 || sink.last.ErrorMsg == "" || strings.Contains(sink.last.ErrorMsg, "private") {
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

func (s *slowOperationStore) InsertOperationLog(ctx context.Context, _ *domain.OperationLog) (int64, error) {
	n := s.saved.Add(1)
	if n == 1 {
		close(s.started)
	}
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-s.release:
		return int64(n), nil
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

func (db *panicOnceStore) InsertOperationLog(context.Context, *domain.OperationLog) (int64, error) {
	db.calls++
	if db.calls == 1 {
		panic("private")
	}
	return 1, nil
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
