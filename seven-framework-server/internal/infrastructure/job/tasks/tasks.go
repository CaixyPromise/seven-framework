// Package tasks runs typed, at-least-once business tasks on the application's
// existing Outbox and scheduler. Handlers must tolerate duplicate execution.
package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	dbstore "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/job/executor"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/messaging/outbox"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xcontext"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xid"
	"go.opentelemetry.io/otel/propagation"
	"go.uber.org/zap"
)

const (
	owner         = "task"
	maxBytes      = 16 << 10
	batchSize     = 20
	concurrency   = 4
	timeout       = 30 * time.Second
	resultTimeout = 3 * time.Second
	leaseMargin   = 2 * time.Second
)

// ErrLeaseLost indicates a newer claim superseded the worker's completion token.
var ErrLeaseLost = errors.New("task lease lost")

var (
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,63}$`)
	retryDelays   = [...]time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}
	errNotStarted = errors.New("task canceled before execution")
	errInvalid    = errors.New("invalid task payload")
	errPanic      = errors.New("task handler panicked")
)

type handler func(context.Context, json.RawMessage) error

type Queue struct {
	store    *outbox.Store
	scope    string
	ids      *xid.Generator
	log      *zap.Logger
	mu       sync.RWMutex
	handlers map[string]handler
	name     string
	leaseTTL time.Duration
}

func New(store *outbox.Store, scope string, ids *xid.Generator, log *zap.Logger) *Queue {
	if log == nil {
		log = zap.NewNop()
	}
	return &Queue{store: store, scope: strings.TrimSpace(scope), ids: ids, log: log, handlers: make(map[string]handler)}
}

// Dedicated creates an independently scheduled collection of short, idempotent
// tasks. Register its job once and its handlers only here. The same claim policy
// applies to RunReady and scheduled recovery. The parent queue is unchanged.
func (q *Queue) Dedicated(name string, executionTimeout time.Duration) (*Queue, error) {
	if q == nil || !namePattern.MatchString(name) || executionTimeout <= 0 || executionTimeout > timeout {
		return nil, errors.New("invalid dedicated task queue")
	}
	ttl := executionTimeout + resultTimeout + leaseMargin
	scoped, err := q.store.WithLeaseTTL(ttl)
	if err != nil {
		return nil, err
	}
	queue := New(scoped, q.scope, q.ids, q.log)
	queue.name = name
	queue.leaseTTL = ttl
	return queue, nil
}

// SchedulerLockTTL caps the outer polling lock as well as the row lease.
// Zero leaves the shared queue on its configured scheduler default.
func (q *Queue) SchedulerLockTTL() time.Duration { return q.leaseTTL }

// Task binds an enqueue operation to the registered payload type.
type Task[T any] struct {
	queue *Queue
	name  string
}

// Register is called by a module at installation. Keep the name stable across
// deployments and use a new name for incompatible payload schemas.
func Register[T any](q *Queue, name string, handle func(context.Context, T) error) (*Task[T], error) {
	if q == nil || q.store == nil || q.ids == nil || q.scope == "" || len(q.scope) > 128 {
		return nil, errors.New("task queue is not configured")
	}
	if !namePattern.MatchString(name) || handle == nil {
		return nil, errors.New("invalid task name or handler")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.handlers[name]; ok {
		return nil, fmt.Errorf("task %q already registered", name)
	}
	q.handlers[name] = func(ctx context.Context, raw json.RawMessage) error {
		var payload T
		if bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &payload) != nil {
			return errInvalid
		}
		return handle(ctx, payload)
	}
	return &Task[T]{queue: q, name: name}, nil
}

type message struct {
	Payload     json.RawMessage `json:"payload"`
	TraceParent string          `json:"traceparent,omitempty"`
	TraceID     string          `json:"traceId,omitempty"`
}

// Enqueue uses the caller's transaction when present. Store only references
// and non-sensitive input. The returned ID is stable across retries.
func (t *Task[T]) Enqueue(ctx context.Context, payload T) (string, error) {
	return t.EnqueueAt(ctx, payload, time.Time{})
}

// EnqueueAt stores the initial eligibility time in the same Outbox insert.
func (t *Task[T]) EnqueueAt(ctx context.Context, payload T, due time.Time) (string, error) {
	if t == nil || t.queue == nil {
		return "", errors.New("task is not registered")
	}
	if dbstore.TxFromContext(ctx) != nil && dbstore.SQLXFromContext(ctx) == nil {
		return "", errors.New("task enqueue requires the application SQLX transactor")
	}
	raw, err := json.Marshal(payload)
	if err != nil || bytes.Equal(raw, []byte("null")) || len(raw) > maxBytes {
		return "", errInvalid
	}
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	_, traceID := xcontext.EnsureContextTraceID(ctx)
	body, err := json.Marshal(message{Payload: raw, TraceParent: carrier.Get("traceparent"), TraceID: traceID})
	if err != nil || len(body) > maxBytes {
		return "", errInvalid
	}
	q := t.queue
	id := q.ids.NextID()
	key := strconv.FormatInt(id, 10)
	event := outbox.Event{
		NextRetryAt: due, ID: id, EventID: "task:" + key, EventOwner: owner, ScopeID: q.scope,
		EventType: t.name, AggregateType: owner, AggregateID: key, Payload: string(body),
	}
	if err := q.store.Append(ctx, &event); err != nil {
		return "", err
	}
	return event.EventID, nil
}

type idKey struct{}
type leaseKey struct{}

// OwnsLease lets a handler fence its own progress writes without exposing the
// queue's capability through a public accessor.
func OwnsLease(ctx context.Context, token string) bool {
	current, _ := ctx.Value(leaseKey{}).(string)
	return current != "" && current == token
}

// ID returns the stable task ID inside a handler, or an empty string elsewhere.
func ID(ctx context.Context) string {
	id, _ := ctx.Value(idKey{}).(string)
	return id
}

type permanentError struct{ error }

func (e permanentError) Unwrap() error { return e.error }

// Permanent marks a non-retryable business failure.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

func (q *Queue) Name() string {
	if q.name != "" {
		return "business_tasks:" + q.scope + ":" + q.name
	}
	return "business_tasks:" + q.scope
}
func (q *Queue) Spec() string { return "@every 1s" }
func (q *Queue) HasHandlers() bool {
	q.mu.RLock()
	defer q.mu.RUnlock()
	return len(q.handlers) > 0
}

// Run drains one bounded batch. Only registered types are selected, so an old
// replica cannot discard work that is understood only by a newer deployment.
func (q *Queue) Run(ctx context.Context) error {
	if dbstore.TxFromContext(ctx) != nil || dbstore.SQLXFromContext(ctx) != nil {
		return errors.New("cannot run tasks inside a business transaction")
	}
	q.mu.RLock()
	handlers := maps.Clone(q.handlers)
	q.mu.RUnlock()
	if len(handlers) == 0 {
		return nil
	}
	events, err := q.store.ListReadyExactScope(ctx, owner, q.scope, slices.Sorted(maps.Keys(handlers)), maxBytes, batchSize)
	if err != nil {
		return err
	}
	return executor.Batch(ctx, events, concurrency, func(ctx context.Context, e outbox.Event) error {
		return q.claimAndExecute(ctx, e, handlers[e.EventType])
	})
}

func (q *Queue) Scope() string { return q.scope }

// RunReady offers a low latency path for one already committed command.
// Scheduler and caller compete for the same fenced lease. A nil error does
// not mean business success: the caller reads the durable completion state.
func (t *Task[T]) RunReady(ctx context.Context, id string) error {
	if t == nil || t.queue == nil {
		return errors.New("task is not registered")
	}
	if dbstore.TxFromContext(ctx) != nil || dbstore.SQLXFromContext(ctx) != nil {
		return errors.New("cannot run tasks inside a business transaction")
	}
	q := t.queue
	event, err := q.store.FindReadyForScope(ctx, owner, q.scope, t.name, id)
	if err != nil || event == nil {
		return err
	}
	q.mu.RLock()
	handle := q.handlers[t.name]
	q.mu.RUnlock()
	return q.claimAndExecute(ctx, *event, handle)
}

func (q *Queue) claimAndExecute(ctx context.Context, e outbox.Event, handle handler) error {
	if handle == nil || e.EventOwner != owner || e.ScopeID != q.scope {
		return errors.New("task routing mismatch")
	}
	lease, claimed, err := q.store.ClaimAttemptForScope(ctx, owner, q.scope, e.EventType, e.ID, "business_tasks", e.RetryCount)
	if err != nil || !claimed {
		return err
	}
	if q.leaseTTL > 0 {
		// Include time spent acquiring the database row. A slow claim must not
		// start a new publish when only the completion reserve remains.
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, lease.Until.Add(-resultTimeout-leaseMargin))
		defer cancel()
	}
	return q.execute(ctx, e, lease.Token, handle)
}

func (q *Queue) execute(ctx context.Context, e outbox.Event, token string, handle handler) error {
	var msg message
	if e.PayloadOversized || json.Unmarshal([]byte(e.Payload), &msg) != nil {
		msg = message{}
	}
	ready := e.NextRetryAt
	if ready.IsZero() {
		ready = e.CreateTime
	}
	if xcontext.IsCanonicalTraceID(msg.TraceID) {
		ctx = xcontext.WithTraceID(ctx, msg.TraceID)
	}
	ctx, finish := executor.Start(ctx, "task."+e.EventType, msg.TraceParent, e.RetryCount, ready.UnixMilli())
	started := time.Now()
	ctx = context.WithValue(ctx, leaseKey{}, token)
	handlerErr := invoke(context.WithValue(ctx, idKey{}, e.EventID), handle, msg.Payload)
	finish(handlerErr)
	status, code, count, next := outcome(handlerErr, e.RetryCount)
	// The scheduler deadline may have expired while the handler was running.
	// Give the fenced result write its own short deadline.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), resultTimeout)
	defer cancel()
	marked, err := q.store.MarkForScope(save, owner, q.scope, e.EventType, e.ID, token, status, code, count, next)
	if err != nil {
		return err
	}
	if !marked {
		return ErrLeaseLost
	}
	level := zap.InfoLevel
	if handlerErr != nil {
		level = zap.WarnLevel
	}
	q.log.Log(level, "business_task",
		zap.String("task", e.EventType), zap.String("taskId", e.EventID),
		zap.String("traceId", xcontext.TraceIDFromContext(ctx)), zap.Int("attempt", e.RetryCount+1),
		zap.Duration("elapsed", time.Since(started)), zap.String("status", status), zap.String("reason", code))
	return nil
}

func invoke(ctx context.Context, handle handler, raw json.RawMessage) (err error) {
	defer func() {
		if recover() != nil {
			err = errPanic
		}
	}()
	if len(raw) == 0 {
		return errInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if ctx.Err() != nil {
		return errNotStarted
	}
	return handle(ctx, raw)
}

// Never persist handler errors, which may contain payloads or credentials.
func outcome(err error, retries int) (string, string, int, *time.Time) {
	if err == nil {
		return "DONE", "", retries, nil
	}
	var hold deferred
	if errors.As(err, &hold) {
		if now := time.Now(); hold.at.Before(now) {
			hold.at = now
		}
		return "PENDING", "", retries, &hold.at
	}
	var permanent permanentError
	code := "TASK_FAILED"
	switch {
	case errors.Is(err, errNotStarted):
		return "PENDING", "", retries, nil
	case errors.Is(err, errInvalid):
		return "DEAD", "TASK_INVALID", retries + 1, nil
	case errors.As(err, &permanent):
		return "DEAD", "TASK_PERMANENT", retries + 1, nil
	case errors.Is(err, errPanic):
		code = "TASK_PANIC"
	case errors.Is(err, context.DeadlineExceeded):
		code = "TASK_TIMEOUT"
	}
	if retries < 0 || retries >= len(retryDelays) {
		return "DEAD", code, retries + 1, nil
	}
	next := time.Now().Add(retryDelays[retries])
	var scheduled scheduledError
	if errors.As(err, &scheduled) && scheduled.at.After(next) {
		next = scheduled.at
	}
	return "FAILED", code, retries + 1, &next
}

// RetryAt respects a provider's later retry window without bypassing the retry budget.
type scheduledError struct {
	error
	at time.Time
}

func (e scheduledError) Unwrap() error { return e.error }
func RetryAt(err error, at time.Time) error {
	if err == nil {
		return nil
	}
	return scheduledError{err, at}
}

// DeferUntil reschedules work that could not start (for example, a rate limit).
type deferred struct{ at time.Time }

func (d deferred) Error() string    { return "task deferred" }
func DeferUntil(at time.Time) error { return deferred{at} }
