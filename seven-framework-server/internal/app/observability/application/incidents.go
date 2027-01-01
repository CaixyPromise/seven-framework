package application

import (
	"context"
	"strings"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/facade"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
)

func (s *Service) AlertTasks(ctx context.Context, id string) (map[string]facade.TaskProgress, error) {
	c, _, err := s.loadAlerts(ctx)
	if err != nil {
		return nil, err
	}
	if c.Book == nil || s.alerts.Progress == nil {
		return nil, apperrors.ServiceUnavailable("任务查询未启用")
	}
	x := c.Book.Incidents[id]
	if x == nil {
		return nil, apperrors.NotFound("事件不存在或已归档")
	}
	ids := make([]string, 0, len(x.Tasks))
	for _, t := range x.Tasks {
		ids = append(ids, t.ID)
	}
	data, err := s.alerts.Progress(ctx, ids)
	if err != nil {
		return nil, apperrors.ServiceUnavailable("读取通知任务失败")
	}
	return data, nil
}

func (s *Service) respond(ctx context.Context, b *domain.AlertBook, u facade.AlertUpdate, now time.Time) (bool, error) {
	a := u.Action
	if u.Policy != nil || u.Inherit || u.Rule != (domain.Rule{}) || strings.TrimSpace(u.Actor) == "" {
		return false, apperrors.Params("请单独提交事件操作")
	}
	if a.Kind == "ack" {
		x := b.Incidents[a.IncidentID]
		if x == nil || x.Rule.Metric != u.Metric || x.Closed != nil {
			return false, apperrors.ObjectState("事件已结束或不存在，请刷新后重试")
		}
		return x.Acknowledge(now, u.Actor), nil
	}
	if (domain.Rule{Metric: u.Metric}).Title() == "" {
		return false, apperrors.Params("未知告警指标")
	}
	plan := b.Plans[u.Metric]
	switch a.Kind {
	case "silence":
		if q := a.Quiet; q != nil && (q.Start.IsZero() || !q.Start.Before(q.End) || !now.Before(q.End) || q.End.Sub(q.Start) > 30*24*time.Hour) {
			return false, apperrors.Params("请选择未结束且不超过 30 天的静默时段")
		}
		plan.Quiet = a.Quiet
	case "escalation":
		if a.Delay == 0 && a.Escalation == nil {
			plan.Delay, plan.Escalation = 0, nil
		} else {
			p := a.Escalation
			if a.Delay < 5 || a.Delay > 86400 || a.Delay%5 != 0 || p == nil {
				return false, apperrors.Params("升级等待应为 5 秒至 24 小时，按 5 秒递增")
			}
			p.DigestSeconds = 60
			if err := p.Normalize(); err != nil {
				return false, apperrors.Params(err.Error())
			}
			if !p.Supports("inbox") && !p.Supports("email") && !p.Supports("feishu") && !p.Supports("wecom") {
				return false, apperrors.Params("请指定升级接收人")
			}
			if err := s.alerts.validate(ctx, p); err != nil {
				return false, err
			}
			plan.Delay, plan.Escalation = a.Delay, p
		}
		plan.Revision = b.Version + 1
	default:
		return false, apperrors.Params("未知告警操作")
	}
	b.Version++
	b.Plans[u.Metric] = plan
	b.RecordPlanChange(u.Metric, now, u.Actor, a.Kind)
	return true, nil
}
