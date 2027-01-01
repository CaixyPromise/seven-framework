package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	authorizationfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/authorization/facade"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/response"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/limiter"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xcontext"
	"github.com/cloudwego/hertz/pkg/app"
	"golang.org/x/sync/semaphore"
)

type admissionKey struct{}
type streamAdmission struct {
	handshake authorizationfacade.RealtimeHandshake
	userID    int64
	changes   <-chan struct{}
	release   func()
	slots     *semaphore.Weighted
}

// StreamAdmission limits concurrent handshakes and the REST reads they trigger, never live subscriptions.
// Reserve at least 40% of a multi-connection pool for other requests and background jobs.
func (h *Handler) StreamAdmission(prefix, scope string, pool int, limits limiter.Limiter) app.HandlerFunc {
	prefix = strings.TrimRight(prefix, "/")
	base := prefix + "/notification/inbox/"
	limit := max(1, pool*3/5)
	h.refresh.SetLimit(limit)
	slots := semaphore.NewWeighted(int64(limit))
	return func(ctx context.Context, r *app.RequestContext) {
		isStream := r.FullPath() == base+"stream"
		refresh := r.FullPath() == prefix+authorizationfacade.CurrentUserPath || r.FullPath() == prefix+authorizationfacade.CurrentMenusPath
		if !r.IsGet() || (!isStream && !refresh && r.FullPath() != base+"unread-count") {
			r.Next(ctx)
			return
		}
		if refresh {
			// An auth failure can be HTTP 200. Count a panic or an early
			// admission failure as unsuccessful, without parsing response bodies.
			ok := false
			defer func() { h.refresh.Result(ok) }()
			if !h.reserve(ctx, slots, r) {
				return
			}
			defer h.release(slots)
			r.Next(ctx)
			code, _ := xcontext.ResponseError(r)
			ok = r.Response.StatusCode() == 200 && code == 0 && len(r.Response.Body()) > 0
			return
		}
		if !h.reserve(ctx, slots, r) {
			return
		}
		if !isStream {
			defer h.release(slots)
			r.Next(ctx)
			return
		}
		a := &streamAdmission{slots: slots, release: sync.OnceFunc(func() { h.release(slots) })}

		defer a.release()
		var stop func()
		defer func() {
			if stop != nil {
				stop()
			}
		}()
		if r.Query("authorizationRevision") == "1" && h.authorizationChanges != nil {
			a.handshake.Subscribe = func(ctx context.Context, id int64) error {
				if limits != nil {
					decision, err := limits.AllowDefault(ctx, fmt.Sprintf("inbox:stream:%s:%d", scope, id))
					if err != nil && !errors.Is(err, limiter.ErrRateLimited) {
						return apperrors.ServiceUnavailable("暂时无法建立连接")
					}
					if !decision.Allowed || err != nil {
						return apperrors.RateLimited("连接频繁，请稍后重试")
					}
				}
				a.userID = id
				a.changes, stop = h.authorizationChanges(id)
				return nil
			}
			ctx = authorizationfacade.WithRealtimeHandshake(ctx, &a.handshake)
		}
		r.Next(context.WithValue(ctx, admissionKey{}, a))
	}
}

// Replays or a bulk role update can wake many existing streams at once.
// If no slot becomes available, close the stream and let reconnect reconcile
// it instead of emitting an empty hint that fans out into extra REST reads.
func (h *Handler) changedHint(ctx context.Context, a *streamAdmission, userID int64, versioned bool) (authorizationHint, error) {
	if a != nil && versioned {
		if err := h.acquire(ctx, a.slots); err != nil {
			return authorizationHint{}, err
		}
		defer h.release(a.slots)
	}
	return h.authorizationHint(ctx, userID, versioned), nil
}

func (h *Handler) reserve(ctx context.Context, slots *semaphore.Weighted, r *app.RequestContext) bool {
	if h.acquire(ctx, slots) == nil {
		return true
	}
	r.Header("Retry-After", "1")
	response.Error(r, apperrors.ServiceUnavailable("连接繁忙，请稍后重试"))
	r.Abort()
	return false
}
func (h *Handler) acquire(ctx context.Context, slots *semaphore.Weighted) error {
	if ctx.Err() == nil && slots.TryAcquire(1) {
		h.refresh.Admit(false, 0, true)
		return nil
	}
	start := time.Now()
	h.refresh.Queue()
	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err := slots.Acquire(wait, 1)
	h.refresh.Admit(true, time.Since(start), err == nil)
	return err
}
func (h *Handler) release(slots *semaphore.Weighted) {
	h.refresh.Release()
	slots.Release(1)
}
