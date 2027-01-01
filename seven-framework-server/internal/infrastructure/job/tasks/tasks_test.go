package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/messaging/outbox"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xid"
)

func TestRegistrationAndPayloadGuards(t *testing.T) {
	ids, err := xid.New(1)
	if err != nil {
		t.Fatal(err)
	}
	q := New(outbox.NewStore(nil), "local", ids, nil)
	if q.HasHandlers() || q.Run(t.Context()) != nil {
		t.Fatal("empty queue queried storage")
	}
	fn := func(context.Context, string) error { return nil }
	for _, name := range []string{"", "bad name", "Orders", "x/y", strings.Repeat("x", 65)} {
		if _, err := Register(q, name, fn); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if _, err := Register(New(q.store, "", ids, nil), "demo", fn); err == nil {
		t.Fatal("empty scope accepted")
	}
	if _, err := Register[string](q, "demo", nil); err == nil {
		t.Fatal("nil handler")
	}
	task, err := Register(q, "demo.refresh", fn)
	if err != nil || !q.HasHandlers() {
		t.Fatal(err)
	}
	if _, err := Register(q, "demo.refresh", fn); err == nil {
		t.Fatal("duplicate registration")
	}
	if _, err := task.Enqueue(t.Context(), strings.Repeat("x", maxBytes-2)); !errors.Is(err, errInvalid) {
		t.Fatal("missing bound on envelope")
	}
	for _, raw := range []string{"true", "null", "{"} {
		if !errors.Is(q.handlers[task.name](t.Context(), json.RawMessage(raw)), errInvalid) {
			t.Fatal("unexpected payload accepted")
		}
	}
}

func TestHandlerOutcome(t *testing.T) {
	failure := errors.New("sensitive information")
	for _, tc := range []struct {
		err            error
		previous       int
		status, reason string
		count          int
	}{
		{nil, 1, "DONE", "", 1},
		{failure, 0, "FAILED", "TASK_FAILED", 1},
		{context.DeadlineExceeded, 1, "FAILED", "TASK_TIMEOUT", 2},
		{errPanic, 2, "FAILED", "TASK_PANIC", 3},
		{failure, 3, "DEAD", "TASK_FAILED", 4},
		{fmt.Errorf("wrapped: %w", Permanent(failure)), 0, "DEAD", "TASK_PERMANENT", 1},
		{errInvalid, 0, "DEAD", "TASK_INVALID", 1},
		{errNotStarted, 3, "PENDING", "", 3},
	} {
		start := time.Now()
		status, reason, count, next := outcome(tc.err, tc.previous)
		if status != tc.status || reason != tc.reason || count != tc.count || (next != nil) != (status == "FAILED") {
			t.Errorf("outcome %s %s %d %v", status, reason, count, next)
		}
		if next != nil && next.Before(start.Add(retryDelays[tc.previous])) {
			t.Fatal("retry scheduled early")
		}
	}
}

func TestInvocationHonorsCancellationAndContainsPanic(t *testing.T) {
	fn := func(ctx context.Context, _ json.RawMessage) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > timeout {
			t.Error("unbounded task")
		}
		panic("private payload")
	}
	raw := json.RawMessage("{}")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if invoke(ctx, fn, raw) != errNotStarted {
		t.Fatal("spent an attempt after cancellation")
	}
	if invoke(t.Context(), fn, raw) != errPanic {
		t.Fatal("panic was not classified")
	}
}

func TestDedicatedQueueIsolatesRegistrationAndLease(t *testing.T) {
	ids, err := xid.New(1)
	if err != nil {
		t.Fatal(err)
	}
	parent := New(outbox.NewStore(nil), "node:blue", ids, nil)
	for _, limit := range []time.Duration{-time.Second, 0, timeout + 1} {
		if _, err := parent.Dedicated("refresh", limit); err == nil {
			t.Fatalf("accepted timeout %v", limit)
		}
	}
	q, err := parent.Dedicated("refresh", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Register(q, "refresh", func(context.Context, int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if q.Scope() != parent.Scope() || q.Name() == parent.Name() || q.store == parent.store || !q.HasHandlers() || parent.HasHandlers() {
		t.Fatal("unexpected sharing of queue handlers or scope")
	}
	if parent.SchedulerLockTTL() != 0 || q.SchedulerLockTTL() != 7*time.Second {
		t.Fatal("incorrect lock budget")
	}
}
