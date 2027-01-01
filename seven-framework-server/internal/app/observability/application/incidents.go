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
	plan := b.Plans[u.Metric]
	if err := plan.Change(a.Kind, u.Metric, a.Quiet, a.Delay, a.Escalation, now); err != nil {
		return false, apperrors.Params(err.Error())
	}
	if a.Kind == "escalation" && plan.Escalation != nil {
		if err := s.alerts.validate(ctx, plan.Escalation); err != nil {
			return false, err
		}
	}
	b.ApplyPlan(u.Metric, plan, now, u.Actor, a.Kind)
	return true, nil
}
