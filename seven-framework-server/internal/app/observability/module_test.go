package observability

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/domain"
	obsfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/facade"
	obshandler "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/handler"
	adminfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/system/admin/facade"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/securitycontext"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

func TestModulePermissionGuards(t *testing.T) {
	engine := server.Default()
	engine.Use(func(ctx context.Context, reqCtx *app.RequestContext) {
		if string(reqCtx.Request.Header.Peek("X-Test-Login")) == "true" {
			securitycontext.Set(reqCtx, &securitycontext.UserContext{
				UserID:      1001,
				Username:    "admin",
				Permissions: splitPermissions(string(reqCtx.Request.Header.Peek("X-Test-Permissions"))),
			})
		}
		reqCtx.Next(ctx)
	})
	module := &Module{handler: obshandler.NewHandler(fakeObservabilityService{})}
	module.Mount(engine.Engine)
	const metricsPath = "/observability/authorization"
	const alerts = "/observability/alerts"
	view := ut.Header{Key: "X-Test-Permissions", Value: "admin:observability:view"}
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", alerts, nil), apperrors.CodeNotLogin)
	login := ut.Header{Key: "X-Test-Login", Value: "true"}
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", metricsPath+"/alerts", nil, login, view), apperrors.CodeSuccess)
	reader := ut.PerformRequest(engine.Engine, "GET", alerts, nil, login, view)
	assertBusinessCode(t, reader, apperrors.CodeSuccess)
	if strings.Contains(reader.Body.String(), `"policy"`) {
		t.Fatal("recipients exposed to reader")
	}
	configOnly := ut.Header{Key: "X-Test-Permissions", Value: "admin:observability:view,system:config:edit"}
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "POST", alerts, nil, login, configOnly), apperrors.CodeForbidden)
	editor := ut.Header{Key: "X-Test-Permissions", Value: "admin:observability:view,system:config:edit,system:notification:channel:edit"}
	if !strings.Contains(ut.PerformRequest(engine.Engine, "GET", alerts, nil, login, editor).Body.String(), `"policy"`) {
		t.Fatal("missing editor policy")
	}
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "POST", alerts, nil, login, view), apperrors.CodeForbidden)
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "POST", alerts, nil, login, ut.Header{Key: "X-Test-Permissions", Value: "system:config:edit"}), apperrors.CodeForbidden)
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", metricsPath, nil), apperrors.CodeNotLogin)
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", metricsPath, nil, login), apperrors.CodeForbidden)
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", metricsPath, nil, login, ut.Header{Key: "X-Test-Permissions", Value: "admin:observability:view"}), apperrors.CodeSuccess)

	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", "/observability/overview", nil), apperrors.CodeNotLogin)
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", "/observability/overview", nil,
		ut.Header{Key: "X-Test-Login", Value: "true"},
	), apperrors.CodeForbidden)
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", "/observability/overview", nil,
		ut.Header{Key: "X-Test-Login", Value: "true"},
		ut.Header{Key: "X-Test-Permissions", Value: "admin:observability:view"},
	), apperrors.CodeSuccess)

	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", "/observability/logs/page", nil,
		ut.Header{Key: "X-Test-Login", Value: "true"},
		ut.Header{Key: "X-Test-Permissions", Value: "admin:observability:view"},
	), apperrors.CodeForbidden)
	assertBusinessCode(t, ut.PerformRequest(engine.Engine, "GET", "/observability/logs/page", nil,
		ut.Header{Key: "X-Test-Login", Value: "true"},
		ut.Header{Key: "X-Test-Permissions", Value: "admin:runtime-log:view"},
	), apperrors.CodeSuccess)
}

type fakeObservabilityService struct{}

func (fakeObservabilityService) RefreshMetrics(context.Context, string, string) (*obsfacade.RefreshVO, error) {
	return &obsfacade.RefreshVO{}, nil
}

func (fakeObservabilityService) GetOverview(context.Context, string, string) (*obsfacade.OverviewVO, error) {
	return &obsfacade.OverviewVO{GeneratedAt: time.Now().UTC(), SelectedPlatformKey: "sso", RangeKey: "24h"}, nil
}
func (fakeObservabilityService) PageLogs(context.Context, adminfacade.RuntimeLogQueryDTO) (*adminfacade.PageResult[adminfacade.RuntimeLogLineDTO], error) {
	return &adminfacade.PageResult[adminfacade.RuntimeLogLineDTO]{Current: 1, Size: 20, Records: []adminfacade.RuntimeLogLineDTO{}}, nil
}
func (fakeObservabilityService) StreamLogs(context.Context, adminfacade.RuntimeLogStreamRequestDTO, int64) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("event: heartbeat\ndata: {}\n\n")), nil
}

func assertBusinessCode(t *testing.T, recorder *ut.ResponseRecorder, expected int) {
	t.Helper()
	if recorder.Code != 200 {
		t.Fatalf("unexpected status: %d body=%s", recorder.Code, recorder.Body.String())
	}
	var result struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v body=%s", err, recorder.Body.String())
	}
	if result.Code != expected {
		t.Fatalf("expected code %d, got %d body=%s", expected, result.Code, recorder.Body.String())
	}
}

func splitPermissions(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	items := strings.Split(raw, ",")
	result := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func (fakeObservabilityService) Alerts(context.Context) (*obsfacade.AlertCenter, error) {
	book := domain.DefaultAlerts()
	book.Overrides = map[string]*domain.Delivery{"redis": {Policy: &domain.Policy{Users: []string{"3"}}}}
	return &obsfacade.AlertCenter{Book: &book}, nil
}
func (fakeObservabilityService) UpdateAlert(context.Context, obsfacade.AlertUpdate) (*obsfacade.AlertCenter, error) {
	return &obsfacade.AlertCenter{}, nil
}

func (fakeObservabilityService) AlertTasks(context.Context, string) (map[string]obsfacade.TaskProgress, error) {
	return nil, nil
}
