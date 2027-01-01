package smoke

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/job/scheduler"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/job/tasks"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/messaging/outbox"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xid"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/zap"
)

// Exercise the durable queue against the disposable smoke database only.
func verifyBusinessTasks(t *testing.T, driver, dsn string) {
	t.Helper()
	cfg := config.DatasourceConfig{Driver: driver}
	if driver == "mysql" {
		cfg.MySQL.Enabled, cfg.MySQL.DSN = true, dsn
	} else {
		cfg.Postgres.Enabled, cfg.Postgres.DSN = true, dsn
	}
	db, err := datasource.NewProvider(cfg, nil)
	check(t, err)
	defer db.Close()
	ctx := t.Context()
	ids, err := xid.New(301)
	check(t, err)
	events := outbox.NewStore(db.SQLX())
	queue := tasks.New(events, "local", ids, zap.NewNop())
	sql := store.MustNewPostgresRenderer([]string{"eventId", "leaseUntil", "nextRetryAt"}).Executor(ctx, db.SQLX())
	assertStatus := func(id, want string) {
		t.Helper()
		var got string
		check(t, sql.QueryRowxContext(ctx, sql.Rebind("SELECT status FROM sys_outbox_event WHERE eventId=?"), id).Scan(&got))
		if got != want {
			t.Fatalf("task %s: status %s, want %s", id, got, want)
		}
	}

	type payload struct{ ItemID int }
	var attempts atomic.Int32
	completed := make(chan struct{}, 1)
	var id string
	task, err := tasks.Register(queue, "smoke.one", func(ctx context.Context, p payload) error {
		if p.ItemID != 42 || tasks.ID(ctx) != id {
			t.Error("unexpected task payload or id")
		}
		if attempts.Add(1) == 1 {
			return errors.New("temporary failure")
		}
		select {
		case completed <- struct{}{}:
		default:
		}
		return nil
	})
	check(t, err)
	permanent, err := tasks.Register(queue, "smoke.fatal", func(context.Context, payload) error {
		return tasks.Permanent(errors.New("invalid item"))
	})
	check(t, err)
	rollback := errors.New("discard task")
	err = db.Transactor().WithinTransaction(ctx, func(tx context.Context) error {
		if _, err := task.Enqueue(tx, payload{1}); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	previous := otel.GetTracerProvider()
	recorder := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(tracer)
	defer otel.SetTracerProvider(previous)
	defer tracer.Shutdown(ctx)
	request, root := tracer.Tracer("smoke").Start(ctx, "submit")
	check(t, db.Transactor().WithinTransaction(request, func(tx context.Context) error {
		if queue.Run(tx) == nil {
			t.Error("polling inside business transaction must be rejected")
		}
		var err error
		id, err = task.Enqueue(tx, payload{42})
		return err
	}))

	root.End()

	// An old deployment without the handler and a different scope must both
	// leave this job untouched.
	for _, tc := range []struct{ scope, name string }{{"local", "smoke.other"}, {"hub", "smoke.one"}} {
		other := tasks.New(events, tc.scope, ids, zap.NewNop())
		_, err := tasks.Register(other, tc.name, func(context.Context, payload) error {
			t.Error("task escaped registration or scope")
			return nil
		})
		check(t, err)
		check(t, other.Run(ctx))
		assertStatus(id, "PENDING")
	}

	// Simulate a crashed worker, then move only its lease into the past.
	event, err := events.FindReadyForScope(ctx, "task", "local", "smoke.one", id)
	check(t, err)
	if event == nil {
		t.Fatal("missing committed task")
	}
	lease, ok, err := events.ClaimForScope(ctx, "task", "local", "smoke.one", event.ID, "interrupted")
	check(t, err)
	if !ok {
		t.Fatal("task not claimable")
	}
	check(t, queue.Run(ctx))
	if attempts.Load() != 0 {
		t.Fatal("rolled back or leased task was run")
	}
	_, err = sql.ExecContext(ctx, sql.Rebind("UPDATE sys_outbox_event SET leaseUntil=? WHERE eventId=?"), time.Now().Add(-time.Hour), id)
	check(t, err)
	// Competing polls may both see this row. Only one may run it.
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- queue.Run(ctx) }()
	}
	check(t, <-results)
	check(t, <-results)
	assertStatus(id, "FAILED")
	var scheduled time.Time
	check(t, sql.QueryRowxContext(ctx, sql.Rebind("SELECT nextRetryAt FROM sys_outbox_event WHERE eventId=?"), id).Scan(&scheduled))
	if scheduled.IsZero() {
		t.Fatal("retry time not recorded")
	}
	changed, err := events.MarkForScope(ctx, "task", "local", "smoke.one", event.ID, lease.Token, "DONE", "", 0, nil)
	check(t, err)
	if changed {
		t.Fatal("stale worker overwrote retry")
	}
	// Let a fresh scheduler pick up the durable retry at its real due time.
	jobs, err := scheduler.New(config.SchedulerConfig{Enabled: true, Timezone: "UTC", Lock: config.SchedulerLockConfig{TTL: time.Minute}}, zap.NewNop(), nil, nil, nil)
	check(t, err)
	check(t, jobs.Register(queue))
	check(t, jobs.Start(ctx))
	select {
	case <-completed:
		if time.Now().Before(scheduled) {
			t.Error("retry ran before its due time")
		}
	case <-time.After(15 * time.Second):
		t.Error("scheduler did not run retry")
	}
	check(t, jobs.Stop(ctx))
	check(t, queue.Run(ctx))
	assertStatus(id, "DONE")
	if attempts.Load() != 2 {
		t.Fatalf("attempts=%d, want one failure and one success", attempts.Load())
	}
	spans := recorder.Ended()
	if len(spans) != 3 || !spans[1].Parent().Equal(root.SpanContext().WithRemote(true)) ||
		len(spans[2].Links()) != 1 || spans[2].Links()[0].SpanContext.SpanID() != root.SpanContext().SpanID() {
		t.Fatal("task lost source trace or retry link")
	}
	failedID, err := permanent.Enqueue(ctx, payload{1})
	check(t, err)
	check(t, queue.Run(ctx))
	assertStatus(failedID, "DEAD")
	t.Log("business task rollback, isolation, lease recovery, retry and completion verified")
	verifyDedicatedLease(t, queue, assertStatus)
}

// Let the first handler return late, after the other queue has naturally
// reclaimed the row. Never change the database clock or the stored deadline.
func verifyDedicatedLease(t *testing.T, parent *tasks.Queue, assertStatus func(string, string)) {
	t.Helper()
	ctx := t.Context()
	const name = "smoke.short"
	a, err := parent.Dedicated(name, 2*time.Second)
	check(t, err)
	b, err := parent.Dedicated(name, 2*time.Second)
	check(t, err)
	started := make(chan struct{})
	finish := make(chan struct{})
	resume := sync.OnceFunc(func() { close(finish) })
	defer resume()
	first, err := tasks.Register(a, name, func(run context.Context, _ int) error {
		deadline, ok := run.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second {
			t.Error("unbounded short task")
		}
		close(started)
		<-finish
		return errors.New("late failure")
	})
	check(t, err)
	id, err := first.Enqueue(ctx, 42)
	check(t, err)
	calls := 0
	_, err = tasks.Register(b, name, func(run context.Context, n int) error {
		if tasks.ID(run) != id || n != 42 {
			t.Error("lost task identity on takeover")
		}
		calls++
		return nil
	})
	check(t, err)
	result := make(chan error, 1)
	go func() { result <- first.RunReady(ctx, id) }()
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("first attempt did not start: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("first claim timed out")
	}
	assertStatus(id, "PROCESSING")
	check(t, b.Run(ctx))
	if calls != 0 {
		t.Fatal("stole a live lease")
	}
	select {
	case <-time.After(a.SchedulerLockTTL() + 100*time.Millisecond):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	check(t, b.Run(ctx))
	assertStatus(id, "DONE")
	resume()
	if err := <-result; !errors.Is(err, tasks.ErrLeaseLost) {
		t.Fatalf("late completion was not fenced: %v", err)
	}
	check(t, b.Run(ctx))
	if calls != 1 {
		t.Fatalf("reclaimed %d times", calls)
	}
	assertStatus(id, "DONE")
	t.Log("dedicated task reclaimed after natural expiry and stale write rejected")
}
