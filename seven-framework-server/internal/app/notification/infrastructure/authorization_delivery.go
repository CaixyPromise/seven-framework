package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/job/tasks"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"
)

const (
	recipientBatch    = 200
	authTopic         = ":authorization:users:v2"
	authorizationTask = "authorization.refresh.v1"
)

// No permissions or session credentials leave the authorization transaction.
// The Outbox task ID stays the same across leases, retries and catch-up.
type authorizationEvent struct {
	ID    string  `json:"id"`
	Users []int64 `json:"users"`
}

type authorizationDelivery struct {
	db   *sqlx.DB
	task *tasks.Task[[]int64]
	fast chan string

	// Owned by the subscription loop. Do not advance on local writes or while offline.
	since time.Time
}

func (b *InboxRealtimeBus) RegisterAuthorizationTasks(parent *tasks.Queue, db *sqlx.DB) (*tasks.Queue, error) {
	if parent == nil || db == nil || parent.Scope() != b.scopeID {
		return nil, errors.New("authorization Outbox scope unavailable")
	}
	q, err := parent.Dedicated(authorizationTask, inboxRealtimePublishWait)
	if err != nil {
		return nil, err
	}
	task, err := tasks.Register(q, authorizationTask, func(ctx context.Context, users []int64) error {
		event := authorizationEvent{ID: tasks.ID(ctx), Users: users}
		if !event.valid() {
			return tasks.Permanent(errors.New("invalid authorization recipients"))
		}
		if err := b.publishAuthorization(ctx, event); err != nil {
			// Infrastructure unavailability must not exhaust the finite business retry budget.
			b.log.Warn("authorization_delivery_deferred", zap.String("taskId", event.ID), zap.Error(err))
			return tasks.DeferUntil(time.Now().Add(2 * time.Second))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	b.delivery = &authorizationDelivery{db: db, task: task, fast: make(chan string, 64), since: time.Now().Add(-time.Second)}
	return q, nil
}

func (e authorizationEvent) valid() bool {
	if e.ID == "" || len(e.ID) > 96 || len(e.Users) == 0 || len(e.Users) > recipientBatch {
		return false
	}
	for _, id := range e.Users {
		if id <= 0 {
			return false
		}
	}
	return true
}

// StageRecipients uses the existing SQLX transaction. A failed append aborts
// the mutation, including all earlier pages. No Redis or SSE writes before commit.
func (b *InboxRealtimeBus) StageRecipients(ctx context.Context, page func(context.Context, int64, int) ([]int64, error)) (func(), error) {
	if page == nil {
		return nil, nil
	}
	d := b.delivery
	if d != nil && store.SQLXFromContext(ctx) == nil {
		return nil, errors.New("authorization Outbox requires transaction")
	}
	var events []authorizationEvent
	var cursor int64
	for {
		users, err := page(ctx, cursor, recipientBatch)
		if err != nil {
			return nil, err
		}
		if len(users) == 0 {
			break
		}
		if len(users) > recipientBatch {
			return nil, errors.New("invalid authorization batch size")
		}
		for _, id := range users {
			if id <= cursor {
				return nil, errors.New("invalid authorization recipient cursor")
			}
			cursor = id
		}
		event := authorizationEvent{Users: users}
		if d != nil {
			event.ID, err = d.task.Enqueue(ctx, users)
			if err != nil {
				return nil, err
			}
		}
		events = append(events, event)
		if len(users) < recipientBatch {
			break
		}
	}
	if len(events) == 0 {
		return nil, nil
	}
	return func() {
		for _, e := range events {
			if d == nil {
				b.hub.authorizationChanged(e.Users)
				continue
			}
			b.accept(e)
			// Best-effort wakeup only. The framework scheduler owns durable retries.
			select {
			case d.fast <- e.ID:
			default:
			}
		}
	}, nil
}

func (b *InboxRealtimeBus) accelerate(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-b.delivery.fast:
			if err := b.delivery.task.RunReady(ctx, id); err != nil {
				b.log.Warn("authorization_accelerate_failed", zap.Error(err))
			}
		}
	}
}

func (b *InboxRealtimeBus) publishAuthorization(ctx context.Context, event authorizationEvent) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	send, cancel := context.WithTimeout(ctx, inboxRealtimePublishWait)
	defer cancel()
	count, err := b.client.Publish(send, b.channel+authTopic, payload).Result()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrInboxRealtimeUnavailable
	}
	return nil
}

// Deduplicate per process, never globally. Every replica may own a distinct
// live SSE connection for the same user.
func (b *InboxRealtimeBus) accept(e authorizationEvent) {
	if !e.valid() {
		return
	}
	b.hub.mu.Lock()
	_, duplicate := b.seen[e.ID]
	if !duplicate {
		b.seen[e.ID] = time.Now()
	}
	b.hub.mu.Unlock()
	if duplicate {
		return
	}
	b.hub.authorizationChanged(e.Users)
}

var authorizationReplayRenderer = store.MustNewPostgresRenderer([]string{"eventId", "eventOwner", "eventType", "scopeId", "updateTime"})

// PUBLISH can succeed while just one peer is disconnected. After Redis
// acknowledges SUBSCRIBE, recover missed tasks even if marked DONE. Include
// PROCESSING to close the publish/mark race. Pending work stays with the queue.
func (b *InboxRealtimeBus) catchUp(ctx context.Context) error {
	d := b.delivery
	if d == nil {
		return nil
	}
	const statement = `SELECT id,eventId,payload FROM sys_outbox_event
 WHERE eventOwner='task' AND scopeId=? AND eventType=? AND id>?
 AND (status='PROCESSING' OR (status='DONE' AND updateTime>=?))
 ORDER BY id LIMIT 100`
	query := d.db.Rebind(authorizationReplayRenderer.Render(d.db, statement))
	var cursor int64
	start := time.Now()
	for {
		var rows []struct {
			ID    int64
			Event string `db:"eventId"`
			Body  string `db:"payload"`
		}
		if err := d.db.SelectContext(ctx, &rows, query, b.scopeID, authorizationTask, cursor, d.since); err != nil {
			return err
		}
		for _, row := range rows {
			var msg struct {
				Users []int64 `json:"payload"`
			}
			if json.Unmarshal([]byte(row.Body), &msg) == nil {
				b.accept(authorizationEvent{ID: row.Event, Users: msg.Users})
			}
			cursor = row.ID
		}
		if len(rows) < 100 {
			break
		}
	}
	b.advance(start)
	return nil
}

// Keep a generous overlap for concurrent transactions, out-of-order delivery
// and clock skew. The overlap and dedup window pause together while disconnected.
func (b *InboxRealtimeBus) advance(now time.Time) {
	d := b.delivery
	cutoff := now.Add(-time.Hour)
	if cutoff.Before(d.since.Add(time.Minute)) {
		return
	}
	d.since = cutoff
	b.hub.mu.Lock()
	defer b.hub.mu.Unlock()
	for id, at := range b.seen {
		if at.Before(cutoff.Add(-time.Hour)) {
			delete(b.seen, id)
		}
	}
}
