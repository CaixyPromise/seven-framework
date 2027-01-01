package observability

import (
	"context"
	"fmt"
	notify "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/facade"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/job/tasks"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/messaging/outbox"
	"strings"
	"time"

	obsapp "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/application"
	obsfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/facade"
	obshandler "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/handler"
	obsinfra "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/infrastructure"
	obsjob "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/job"
	ssofacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/sso/facade"
	adminfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/system/admin/facade"
	bootstrapruntime "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/bootstrap/runtime"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/response"
	dockerinfra "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/docker"
	obsmanager "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/observability"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/core"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/securitycontext"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route"
)

type Dependencies struct {
	Notifications notify.NotificationClient
	Validator     notify.DestinationValidator
	Operations    adminfacade.OperationLogger
	AuditEvents   ssofacade.AuditEventQueryFacade
	Clients       ssofacade.ClientQueryFacade
	Sessions      ssofacade.SessionFacade
	RuntimeLogs   adminfacade.RuntimeLogFacade
}

type Module struct {
	alertLog adminfacade.OperationLogger
	service  *obsapp.Service
	handler  *obshandler.Handler
}

func Install(deps bootstrapruntime.ModuleDeps, refs Dependencies) (*Module, error) {
	if !deps.Config.Observability.Enabled {
		return nil, nil
	}
	if deps.Infra.Obs == nil {
		return nil, fmt.Errorf("observability module requires observability manager")
	}
	if refs.AuditEvents == nil || refs.Clients == nil || refs.Sessions == nil {
		return nil, fmt.Errorf("observability module requires sso read facades")
	}
	store := obsinfra.NewSnapshotStore(deps.Infra.Cache)
	runtimeProvider := obsinfra.NewRuntimeSnapshotProvider(deps.Infra.Obs)
	dependencyHealth := obsinfra.NewDependencyHealthProvider(deps.Infra.CacheMgr)
	service := obsapp.NewService(
		deps.Config.Observability,
		store,
		dependencyHealth,
		runtimeProvider,
		refs.AuditEvents,
		refs.Clients,
		refs.Sessions,
		refs.RuntimeLogs,
		newDockerMetricsAdapter(deps.Infra.Docker),
	)
	if recorder := obsmanager.RefreshRecorder(deps.Infra.Obs); recorder != nil && deps.Infra.Jobs != nil {
		scope, err := deps.Config.Platform.OutboxScope()
		if err != nil {
			return nil, err
		}
		id := strings.TrimSpace(deps.Config.Microservice.Service.InstanceID)
		if id == "" {
			id = fmt.Sprintf("node-%d · %d", deps.Config.ID.Node, deps.Config.Server.Port)
		}
		samples := store.ForRefresh(deps.Config.Cache.Redis.KeyPrefix, scope, id)
		service.BindRefresh(samples)
		if deps.Infra.Tasks != nil && deps.Infra.Datasource != nil && deps.Security.SecretValue != nil && refs.Notifications != nil && refs.Validator != nil {
			alerts := &obsapp.Alerts{Records: obsinfra.AlertStore{DB: deps.Infra.Datasource.SQLX(), Scope: scope, Keys: deps.Security.SecretValue}, Notifications: refs.Notifications, Validator: refs.Validator, Within: deps.Infra.Transactor.WithinTransaction}
			events := outbox.NewStore(deps.Infra.Datasource.SQLX())
			alerts.Ready = func(ctx context.Context) (int, error) { return events.ReadyCount(ctx, scope) }
			const alertTask = "observability.alert.publish"
			alerts.Progress = func(ctx context.Context, ids []string) (map[string]obsfacade.TaskProgress, error) {
				rows, err := events.ProgressForScope(ctx, scope, "task", alertTask, ids)
				data := make(map[string]obsfacade.TaskProgress, len(rows))
				for _, r := range rows {
					data[r.EventID] = obsfacade.TaskProgress{Status: r.Status, Retries: r.RetryCount, Next: r.NextRetryAt, Updated: r.UpdateTime}
				}
				return data, err
			}
			service.BindAlerts(alerts)
			task, err := tasks.Register(deps.Infra.Tasks, alertTask, service.DispatchAlert)
			if err != nil {
				return nil, err
			}
			alerts.Enqueue = task.Enqueue
			if err := deps.Infra.Jobs.Register(obsjob.AlertJob{Evaluate: service.EvaluateAlerts}); err != nil {
				return nil, err
			}
		}
		if err := deps.Infra.Jobs.Register(obsjob.RefreshJob{Collect: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			point := recorder.Cut(time.Now())
			if timer, ok := deps.Infra.Datasource.(interface{ CutSQLPeak() time.Duration }); ok {
				point.Window.SQLChecked = true
				point.Window.SQLPeakMs = float64(timer.CutSQLPeak()) / float64(time.Millisecond)
			}
			health := dependencyHealth.CacheHealth(ctx)
			point.Window.RedisChecked = health.RedisEnabled && health.RedisConfigured
			point.Window.RedisDown = point.Window.RedisChecked && !health.RedisPing
			return samples.Save(ctx, point)
		}}); err != nil {
			return nil, err
		}
	}
	if deps.Infra.Jobs != nil {
		if err := deps.Infra.Jobs.Register(obsjob.NewSnapshotJob(service, deps.Config.Observability.SnapshotIntervalMs)); err != nil {
			return nil, err
		}
	}
	return &Module{alertLog: refs.Operations,
		service: service,
		handler: obshandler.NewHandler(service),
	}, nil
}

type dockerMetricsAdapter struct {
	source dockerinfra.Service
}

func newDockerMetricsAdapter(source dockerinfra.Service) obsapp.DockerMetricsProvider {
	if source == nil {
		return nil
	}
	return dockerMetricsAdapter{source: source}
}

func (a dockerMetricsAdapter) MetricsSnapshot(ctx context.Context) (*obsapp.DockerMetricsSnapshot, error) {
	snapshot, err := a.source.MetricsSnapshot(ctx)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return &obsapp.DockerMetricsSnapshot{
		Enabled:               snapshot.Enabled,
		DaemonHealthy:         snapshot.DaemonHealthy,
		RegistryHealthy:       snapshot.RegistryHealthy,
		ContainerCountByState: snapshot.ContainerCountByState,
		ImageCount:            snapshot.ImageCount,
		ImageSizeBytes:        snapshot.ImageSizeBytes,
		OperationTotal:        snapshot.OperationTotal,
		OperationSucceeded:    snapshot.OperationSucceeded,
		OperationFailed:       snapshot.OperationFailed,
		PolicyViolationTotal:  snapshot.PolicyViolationTotal,
	}, nil
}

func (m *Module) Descriptor() core.ModuleDescriptor {
	return core.ModuleDescriptor{Name: "observability", Prefix: "/observability"}
}

func (m *Module) Mount(engine route.IRouter) {
	if engine == nil || m == nil || m.handler == nil {
		return
	}
	update := m.handler.UpdateAlert
	if m.alertLog != nil {
		update = m.alertLog.Wrap(adminfacade.OperationLogSpec{Operation: adminfacade.OperationTypeConfigUpdate, Description: "维护运行告警规则、通知与事件响应", IncludeParams: false}, update)
	}
	for _, path := range []string{"/observability/alerts", "/observability/authorization/alerts"} {
		engine.GET(path, m.wrapPermission("admin:observability:view", m.handler.Alerts))
		engine.POST(path, m.wrapPermission("admin:observability:view", m.wrapPermission("system:config:edit", m.wrapPermission("system:notification:channel:edit", update))))
	}
	engine.GET("/observability/alerts/incidents/:id/tasks", m.wrapPermission("admin:observability:view", m.handler.AlertTasks))
	engine.GET("/observability/authorization", m.wrapPermission("admin:observability:view", m.handler.RefreshMetrics))
	engine.GET("/observability/overview", m.wrapPermission("admin:observability:view", m.handler.Overview))
	engine.GET("/observability/logs/page", m.wrapPermission("admin:runtime-log:view", m.handler.LogPage))
	engine.GET("/observability/logs/stream", m.wrapPermission("admin:runtime-log:stream", m.handler.LogStream))
}

func (m *Module) wrapPermission(permission string, handler app.HandlerFunc) app.HandlerFunc {
	return func(ctx context.Context, reqCtx *app.RequestContext) {
		if !securitycontext.IsLogin(reqCtx) {
			response.Error(reqCtx, apperrors.Unauthorized("未登录"))
			return
		}
		if !securitycontext.HasPermission(reqCtx, permission) {
			response.Error(reqCtx, apperrors.PermissionDenied(permission))
			return
		}
		handler(ctx, reqCtx)
	}
}
