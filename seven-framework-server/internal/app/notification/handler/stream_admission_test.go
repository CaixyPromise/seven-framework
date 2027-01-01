package handler

import (
	"context"
	"testing"
	"time"

	authorizationfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/authorization/facade"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/limiter"
	"github.com/cloudwego/hertz/pkg/app"
)

type connectLimit struct {
	limiter.Limiter
	deny bool
	key  string
}

func (l *connectLimit) AllowDefault(_ context.Context, key string) (limiter.Decision, error) {
	l.key = key
	if l.deny {
		return limiter.Decision{}, limiter.ErrRateLimited
	}
	return limiter.Decision{Allowed: true}, nil
}

func TestStreamAdmissionScopesAndReleases(t *testing.T) {
	limits := &connectLimit{}
	h := &Handler{}
	subscriptions := 0
	h.BindAuthorizationChanges(func(id int64) (<-chan struct{}, func()) {
		subscriptions++
		return make(chan struct{}, 1), func() { subscriptions-- }
	})
	gate := h.StreamAdmission("/api", "local", 2, limits)
	run := func(ctx context.Context, path string, fn app.HandlerFunc) {
		r := app.NewContext(0)
		r.Request.SetRequestURI(path + "?authorizationRevision=1")
		r.SetFullPath(path)
		r.SetHandlers(app.HandlersChain{gate, fn})
		r.Next(ctx)
	}
	const path = "/api/notification/inbox/stream"
	ran := false
	run(t.Context(), path, func(ctx context.Context, _ *app.RequestContext) {
		ran = true
		handshake := authorizationfacade.HandshakeFromContext(ctx)
		if handshake == nil || handshake.Subscribe(ctx, 12) != nil || limits.key != "inbox:stream:local:12" || subscriptions != 1 {
			t.Fatal("missing scoped subscriber")
		}
		entry := ctx.Value(admissionKey{}).(*streamAdmission)
		if entry.slots.TryAcquire(1) {
			t.Fatal("pool budget exceeded")
		}
		if _, err := h.changedHint(expiredStreamContext(t), entry, 12, true); err == nil {
			t.Fatal("canceled refresh did not leave queue")
		}
		for _, route := range []string{"/api/auth/me", "/api/auth/menus", "/api/notification/inbox/unread-count"} {
			run(expiredStreamContext(t), route, func(context.Context, *app.RequestContext) {
				t.Fatalf("saturated refresh reached authentication: %s", route)
			})
		}
		bypass := false
		run(expiredStreamContext(t), "/api/auth/permissions", func(context.Context, *app.RequestContext) { bypass = true })
		if !bypass {
			t.Fatal("unrelated route blocked")
		}
		entry.release()
		if !entry.slots.TryAcquire(1) {
			t.Fatal("connection retained a handshake permit")
		}
		entry.slots.Release(1)
		for _, route := range []string{"/api/auth/me", "/api/auth/menus"} {
			served := false
			run(t.Context(), route, func(ctx context.Context, _ *app.RequestContext) {
				if entry.slots.TryAcquire(1) || authorizationfacade.HandshakeFromContext(ctx) != nil {
					t.Fatal("refresh did not share stream budget or used a handshake")
				}
				served = true
			})
			if !served || !entry.slots.TryAcquire(1) {
				t.Fatalf("permit leak %s", route)
			}
			entry.slots.Release(1)
		}
	})
	if !ran || subscriptions != 0 {
		t.Fatal("stream did not release subscriber")
	}
	limits.deny = true
	run(t.Context(), path, func(ctx context.Context, _ *app.RequestContext) {
		if authorizationfacade.HandshakeFromContext(ctx).Subscribe(ctx, 12) == nil || subscriptions != 0 {
			t.Fatal("rate limited user subscribed")
		}
	})
}

func expiredStreamContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	t.Cleanup(cancel)
	return ctx
}
