package handler

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/response"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/observability/metrics"
	"github.com/cloudwego/hertz/pkg/app"
)

func TestPermissionMetricsUseBusinessCode(t *testing.T) {
	recorder := metrics.NewRecorder(nil, nil).Refresh
	h := &Handler{}
	h.BindRefreshMetrics(recorder)
	gate := h.StreamAdmission("/seven", "local", 20, nil)
	for i, path := range []string{"auth/me", "auth/menus", "auth/me", "notification/inbox/unread-count", "auth/permissions"} {
		r := app.NewContext(0)
		r.Request.SetRequestURI("/seven/" + path)
		r.SetFullPath("/seven/" + path)
		r.SetHandlers(app.HandlersChain{gate, func(_ context.Context, r *app.RequestContext) {
			if i == 1 {
				response.Error(r, apperrors.PermissionDenied("read"))
				return
			}
			response.Success(r, true)
		}})
		ctx := t.Context()
		if i == 2 {
			ctx = expiredStreamContext(t)
		}
		r.Next(ctx)
	}
	p := recorder.Cut(time.Now())
	if p.Active != 0 || p.Limit != 12 || p.Peak != 1 || p.Requests != 3 || p.Failed != 2 || p.Rejected != 1 || p.WaitCount != 4 {
		t.Fatalf("wrong request or outcome counters %+v", p)
	}
}
