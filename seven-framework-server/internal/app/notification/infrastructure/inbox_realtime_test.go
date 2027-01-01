package infrastructure

import (
	"context"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/domain"
	"github.com/alicebob/miniredis/v2"
	redisclient "github.com/redis/go-redis/v9"
)

func TestInboxRealtimeHubDeliversOnlyNewerHintsToTheirOwner(t *testing.T) {
	hub := newInboxRealtimeHub()
	ownerEvents, stopOwner := hub.Subscribe(42)
	defer stopOwner()
	otherEvents, stopOther := hub.Subscribe(84)
	defer stopOther()

	hub.Publish(domain.InboxChangedIntent{
		ScopeID:        "local",
		UserID:         42,
		ChangeSequence: 5,
		NewUnread:      true,
	})
	first := receiveInboxRealtimeEvent(t, ownerEvents)
	if first.UserID != 42 || first.ChangeSequence != 5 || !first.NewUnread {
		t.Fatalf("first owner event = %#v", first)
	}

	// Pub/Sub may redeliver while a client reconnects. A duplicate or an older
	// hint must not create a second browser-visible event.
	hub.Publish(first)
	hub.Publish(domain.InboxChangedIntent{
		ScopeID:        "local",
		UserID:         42,
		ChangeSequence: 4,
	})
	assertNoInboxRealtimeEvent(t, ownerEvents)
	assertNoInboxRealtimeEvent(t, otherEvents)

	hub.Publish(domain.InboxChangedIntent{
		ScopeID:        "local",
		UserID:         42,
		ChangeSequence: 6,
	})
	second := receiveInboxRealtimeEvent(t, ownerEvents)
	if second.ChangeSequence != 6 || second.NewUnread {
		t.Fatalf("second owner event = %#v", second)
	}
	assertNoInboxRealtimeEvent(t, otherEvents)
}

func TestInboxRealtimeHubCoalescesSlowSubscriberToLatestSequence(t *testing.T) {
	hub := newInboxRealtimeHub()
	events, stop := hub.Subscribe(42)
	defer stop()

	// The SSE writer has a one-event buffer. When it is slow, keep only the
	// newest position while preserving the fact that at least one unread item
	// arrived. REST remains the source of truth for the actual mailbox data.
	hub.Publish(domain.InboxChangedIntent{
		ScopeID:        "local",
		UserID:         42,
		ChangeSequence: 10,
		NewUnread:      true,
	})
	hub.Publish(domain.InboxChangedIntent{
		ScopeID:        "local",
		UserID:         42,
		ChangeSequence: 11,
		NewUnread:      false,
	})

	got := receiveInboxRealtimeEvent(t, events)
	if got.ChangeSequence != 11 || !got.NewUnread {
		t.Fatalf("coalesced event = %#v", got)
	}
	assertNoInboxRealtimeEvent(t, events)
}

func TestInboxRealtimeBusRelaysContentFreeHintAcrossInstances(t *testing.T) {
	mini := miniredis.RunT(t)
	firstClient := redisclient.NewClient(&redisclient.Options{Addr: mini.Addr()})
	secondClient := redisclient.NewClient(&redisclient.Options{Addr: mini.Addr()})
	defer firstClient.Close()
	defer secondClient.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := NewInboxRealtimeBus(firstClient, "seven-test", "local", nil)
	second := NewInboxRealtimeBus(secondClient, "seven-test", "local", nil)
	first.Start(ctx)
	second.Start(ctx)
	waitInboxRealtimeBusReady(t, first)
	waitInboxRealtimeBusReady(t, second)

	events, stop := second.SubscribeInboxChanges(42)
	defer stop()
	if err := first.PublishInboxChanged(context.Background(), domain.InboxChangedIntent{
		ScopeID:        "local",
		UserID:         42,
		ChangeSequence: 8,
		NewUnread:      true,
	}); err != nil {
		t.Fatalf("publish cross-instance hint: %v", err)
	}
	got := receiveInboxRealtimeEvent(t, events)
	if got.ScopeID != "local" || got.UserID != 42 || got.ChangeSequence != 8 || !got.NewUnread {
		t.Fatalf("cross-instance event = %#v", got)
	}
}

func waitInboxRealtimeBusReady(t *testing.T, bus *InboxRealtimeBus) {
	t.Helper()
	select {
	case <-bus.ready:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Redis Pub/Sub subscription")
	}
}

func receiveInboxRealtimeEvent(t *testing.T, events <-chan domain.InboxChangedIntent) domain.InboxChangedIntent {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for inbox realtime event")
		return domain.InboxChangedIntent{}
	}
}

func assertNoInboxRealtimeEvent(t *testing.T, events <-chan domain.InboxChangedIntent) {
	t.Helper()
	select {
	case event := <-events:
		t.Fatalf("unexpected inbox realtime event: %#v", event)
	case <-time.After(40 * time.Millisecond):
	}
}

func TestAuthorizationHintsCoalesceAndUnsubscribeWithoutRedis(t *testing.T) {
	bus := NewInboxRealtimeBus(nil, "test", "local", nil)
	unrelated, stopOther := bus.SubscribeAuthorizationChanges(84)
	defer stopOther()
	one, stop := bus.SubscribeAuthorizationChanges(42)
	two, stopTwo := bus.SubscribeAuthorizationChanges(42)
	defer stopTwo()
	inbox, stopInbox := bus.SubscribeInboxChanges(42)
	defer stopInbox()
	for range 100 {
		bus.hub.authorizationChanged([]int64{42})
	}
	if len(one) != 1 || len(two) != 1 || len(inbox) != 0 || len(unrelated) != 0 {
		t.Fatal("expected a single invalidation per stream and no inbox events")
	}
	<-one
	<-two
	stop()
	stop()
	bus.hub.authorizationChanged([]int64{42})
	if len(one) != 0 || len(two) != 1 {
		t.Fatal("disconnected subscription still received events")
	}
}

func TestAuthorizationHintsUseOnlyTheirScopeAndDoNotEcho(t *testing.T) {
	mini := miniredis.RunT(t)
	client := redisclient.NewClient(&redisclient.Options{Addr: mini.Addr()})
	defer client.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listen := func(scope string, userID int64) <-chan struct{} {
		b := NewInboxRealtimeBus(client, "test", scope, nil)
		b.Start(ctx)
		waitInboxRealtimeBusReady(t, b)
		stream, stop := b.SubscribeAuthorizationChanges(userID)
		t.Cleanup(stop)
		return stream
	}
	peer := listen("local", 42)
	unrelated := listen("local", 84)
	other := listen("other", 42)
	source := NewInboxRealtimeBus(client, "test", "local", nil)
	source.Start(ctx)
	waitInboxRealtimeBusReady(t, source)
	self, stop := source.SubscribeAuthorizationChanges(42)
	defer stop()

	event := authorizationEvent{ID: "task:42", Users: []int64{42}}
	source.accept(event)
	if err := source.publishAuthorization(ctx, event); err != nil {
		t.Fatal(err)
	}
	for _, stream := range []<-chan struct{}{self, peer} {
		select {
		case <-stream:
		case <-time.After(time.Second):
			t.Fatal("missing authorization hint")
		}
	}
	select {
	case <-self:
		t.Fatal("Redis echoed a local authorization change")
	case <-unrelated:
		t.Fatal("unrelated session notified")
	case <-other:
		t.Fatal("hint escaped its scope")
	case <-time.After(60 * time.Millisecond):
	}
}

func TestAuthorizationRecipientsPageByUserIDAndNeverBroadcastOnError(t *testing.T) {
	bus := NewInboxRealtimeBus(nil, "test", "local", nil)
	last, stop := bus.SubscribeAuthorizationChanges(201)
	defer stop()
	outside, stopOutside := bus.SubscribeAuthorizationChanges(202)
	defer stopOutside()
	commit, err := bus.StageRecipients(t.Context(), func(_ context.Context, after int64, limit int) ([]int64, error) {
		if after == 200 {
			return []int64{201}, nil
		}
		if after != 0 || limit != 200 {
			t.Fatalf("invalid cursor %d or limit %d", after, limit)
		}
		ids := make([]int64, limit)
		for i := range ids {
			ids[i] = int64(i + 1)
		}
		return ids, nil
	})
	if err != nil || commit == nil || len(last) > 0 {
		t.Fatal("unexpected staged result", err)
	}
	commit()
	if len(last) != 1 || len(outside) != 0 {
		t.Fatal("incorrect second page audience")
	}
	<-last
	commit, err = bus.StageRecipients(t.Context(), func(context.Context, int64, int) ([]int64, error) { return nil, context.Canceled })
	if err == nil || commit != nil || len(last) != 0 || len(outside) != 0 {
		t.Fatal("failed lookup must not broadcast")
	}
}
