package infrastructure

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/job/tasks"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/messaging/outbox"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xid"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
)

func authorizationFixture(t *testing.T) (*InboxRealtimeBus, sqlmock.Sqlmock) {
	t.Helper()
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = raw.Close()
	})
	db := sqlx.NewDb(raw, "mysql")
	ids, err := xid.New(42)
	if err != nil {
		t.Fatal(err)
	}
	bus := NewInboxRealtimeBus(nil, "test", "node:blue", nil)
	parent := tasks.New(outbox.NewStore(db), "node:blue", ids, nil)
	refresh, err := bus.RegisterAuthorizationTasks(parent, db)
	if err != nil {
		t.Fatal(err)
	}
	if parent.HasHandlers() || !refresh.HasHandlers() || refresh.SchedulerLockTTL() != 7*time.Second {
		t.Fatal("authorization refresh must be registered only on the short-lease queue")
	}
	return bus, mock
}

func TestAuthorizationOutboxRequiresTransactionAndRollsBackOnPageFailure(t *testing.T) {
	bus, mock := authorizationFixture(t)
	stream, stop := bus.SubscribeAuthorizationChanges(1)
	defer stop()
	page := func(_ context.Context, after int64, limit int) ([]int64, error) {
		if after != 0 {
			return []int64{after + 1}, nil
		}
		ids := make([]int64, limit)
		for i := range ids {
			ids[i] = int64(i + 1)
		}
		return ids, nil
	}
	if _, err := bus.StageRecipients(t.Context(), page); err == nil {
		t.Fatal("accepted a non-transactional enqueue")
	}
	failure := errors.New("append failed")
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO sys_outbox_event").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO sys_outbox_event").WillReturnError(failure)
	mock.ExpectRollback()
	err := store.NewSQLXTransactor(bus.delivery.db).WithinTransaction(t.Context(), func(ctx context.Context) error {
		commit, err := bus.StageRecipients(ctx, page)
		if commit != nil {
			t.Fatal("partial batch exposed a callback")
		}
		return err
	})
	if !errors.Is(err, failure) || len(stream) != 0 || len(bus.delivery.fast) != 0 {
		t.Fatalf("partial delivery on error: %v", err)
	}
}

func TestAuthorizationReplayScopesPagesAndDeduplicatesLiveAndLocalHints(t *testing.T) {
	bus, mock := authorizationFixture(t)
	seen, stop := bus.SubscribeAuthorizationChanges(41)
	defer stop()
	missed, stop2 := bus.SubscribeAuthorizationChanges(42)
	defer stop2()
	other, stop3 := bus.SubscribeAuthorizationChanges(43)
	defer stop3()
	bus.accept(authorizationEvent{ID: "task:1", Users: []int64{41}})
	if len(seen) != 1 {
		t.Fatal("missing first event")
	}
	<-seen
	bus.delivery.since = time.Now().Add(-24 * time.Hour)
	before := bus.delivery.since
	const query = "SELECT id,eventId,payload FROM sys_outbox_event.*eventOwner='task' AND scopeId=.*eventType=.*ORDER BY id LIMIT 100"
	expect := func(cursor int64) *sqlmock.ExpectedQuery {
		return mock.ExpectQuery(query).WithArgs("node:blue", authorizationTask, cursor, before)
	}
	expect(0).WillReturnError(context.DeadlineExceeded)
	if bus.catchUp(t.Context()) == nil || bus.delivery.since != before {
		t.Fatal("failed catch-up advanced cursor")
	}
	rows := sqlmock.NewRows([]string{"id", "eventId", "payload"})
	for i := 1; i <= 100; i++ {
		rows.AddRow(i, "task:1", `{"payload":[41]}`)
	}
	expect(0).WillReturnRows(rows)
	expect(100).WillReturnRows(sqlmock.NewRows([]string{"id", "eventId", "payload"}).AddRow(101, "task:101", `{"payload":[42]}`))
	if err := bus.catchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(missed) != 1 || len(seen) != 0 || len(other) != 0 {
		t.Fatal("incorrect replay audience")
	}
	<-missed
	bus.accept(authorizationEvent{ID: "task:101", Users: []int64{42}})
	if len(missed) != 0 {
		t.Fatal("duplicate after replay")
	}
}
