package application

import (
	"context"
	"fmt"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/domain"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xcontext"
)

type recoveryRepository interface {
	ClaimAttempt(context.Context, string, int) (bool, error)
	SweepMail(context.Context, string, time.Time) error
	ResetMail(context.Context, string, int, string) (bool, error)
	DeliveryOverview(context.Context, string) (domain.DeliveryOverview, error)
}

func (s *Service) sweep(ctx context.Context) error {
	r, ok := s.repo.(recoveryRepository)
	if !ok || s.scopeID == "" {
		return nil
	}
	if !s.sweepMu.TryLock() {
		return nil
	}
	defer s.sweepMu.Unlock()
	now := s.now()
	if now.Sub(s.lastSweep) < 30*time.Second {
		return nil
	}
	if err := r.SweepMail(ctx, s.scopeID, now.Add(-3*time.Minute)); err != nil {
		return err
	}
	s.lastSweep = now
	return nil
}

func (s *Service) DeliveryOverview(ctx context.Context) (domain.DeliveryOverview, error) {
	r, ok := s.repo.(recoveryRepository)
	if !ok {
		return domain.DeliveryOverview{}, apperrors.Operation("暂时无法查询投递记录")
	}
	return r.DeliveryOverview(ctx, s.scopeID)
}

func (s *Service) RetryMail(ctx context.Context, id string, version int) error {
	r, ok := s.repo.(recoveryRepository)
	if !ok || s.scopeID == "" || s.tx == nil || !s.tx.Enabled() {
		return apperrors.Operation("暂时无法重试")
	}
	return s.withinTx(ctx, func(tx context.Context) error {
		item, err := s.repo.FindDeliveryByID(tx, id)
		if err != nil {
			return err
		}
		if item == nil {
			return apperrors.NotFound("找不到投递记录")
		}
		scope, err := s.deliveryScope(tx, item)
		if err != nil {
			return err
		}
		if scope != s.scopeID {
			return apperrors.NotFound("找不到投递记录")
		}
		if !item.CanRetryMail() || version != item.RetryCount {
			return apperrors.ObjectState("记录已变化或无法重试，请刷新")
		}
		changed, err := r.ResetMail(tx, id, version, xcontext.TraceIDFromContext(ctx))
		if err != nil {
			return err
		}
		if !changed {
			return apperrors.ObjectState("记录已更新，请刷新")
		}
		msg := domain.DeliveryMessage{MessageID: fmt.Sprintf("notification:%s:manual:%d", id, version), DeliveryID: id, ScopeID: scope, TraceParent: traceParent(ctx), Attempt: version, ReadyAt: s.now().UnixMilli()}
		return s.repo.AppendOutbox(tx, &domain.OutboxEvent{ID: s.nextID(), EventID: msg.MessageID, ScopeID: scope, EventType: domain.OutboxEventNotificationDispatch, AggregateType: domain.OutboxAggregateNotification, AggregateID: id, Payload: mustJSON(msg), Status: "PENDING"})
	})
}
