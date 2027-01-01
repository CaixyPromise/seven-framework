package application

import (
	"context"
	"errors"
	"fmt"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xcontext"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	notify "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/facade"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/facade"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
)

type AlertRecords interface {
	Read(context.Context, *domain.AlertBook) (int, error)
	Write(context.Context, int, *domain.AlertBook) error
}
type Alerts struct {
	Progress      func(context.Context, []string) (map[string]facade.TaskProgress, error)
	Ready         func(context.Context) (int, error)
	Records       AlertRecords
	Notifications notify.NotificationClient
	Validator     notify.DestinationValidator
	Within        func(context.Context, func(context.Context) error) error
	Enqueue       func(context.Context, domain.AlertBatch) (string, error)
}

func (s *Service) BindAlerts(a *Alerts) { s.alerts = a }

func (s *Service) loadAlerts(ctx context.Context) (*facade.AlertCenter, int, error) {
	a := s.alerts
	if a == nil {
		return &facade.AlertCenter{}, 0, nil
	}
	var b domain.AlertBook
	rev, err := a.Records.Read(ctx, &b)
	if err != nil {
		return nil, 0, apperrors.ServiceUnavailable("读取告警配置失败")
	}
	if rev == 0 {
		b = domain.DefaultAlerts()
	}
	b.Upgrade()
	return &facade.AlertCenter{Book: &b}, rev, nil
}

func (s *Service) Alerts(ctx context.Context) (*facade.AlertCenter, error) {
	c, _, err := s.loadAlerts(ctx)
	if err == nil && c.Book != nil && s.refresh != nil {
		now := time.Now()
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		samples, shared := s.refresh.LatestRefresh(bounded, now)
		for _, points := range samples {
			if shared && len(points) > 0 && now.Sub(points[len(points)-1].At) <= 20*time.Second {
				c.Sampling = true
				break
			}
		}
	}
	return c, err
}

func (s *Service) UpdateAlert(ctx context.Context, u facade.AlertUpdate) (*facade.AlertCenter, error) {
	if s.alerts == nil {
		return nil, apperrors.ServiceUnavailable("当前环境未启用告警任务")
	}
	switch {
	case u.Action != nil:
	case u.Inherit:
		if u.Metric == "" || u.Policy != nil || u.Rule != (domain.Rule{}) {
			return nil, apperrors.Params("请选择要恢复默认设置的规则")
		}
	case u.Policy != nil:
		if u.Rule != (domain.Rule{}) {
			return nil, apperrors.Params("请分别保存规则与接收人设置")
		}
	default:
		if u.Metric != "" || !u.Rule.Valid() {
			return nil, apperrors.Params("请检查告警指标、阈值、持续时间、冷却时间和通知渠道")
		}
	}
	for range 3 {
		c, rev, err := s.loadAlerts(ctx)
		if err != nil {
			return nil, err
		}
		if (u.Action == nil || u.Action.Kind != "ack") && u.Version != c.Book.Version {
			break
		}
		if u.Action != nil {
			changed, err := s.respond(ctx, c.Book, u, time.Now().UTC())
			if err != nil {
				return nil, err
			}
			if !changed {
				return s.Alerts(ctx)
			}
		} else if u.Policy != nil || u.Inherit {
			if err := s.updatePolicy(ctx, c.Book, u); err != nil {
				return nil, err
			}
		} else {
			policy := c.Book.Policy
			if d := c.Book.Overrides[u.Rule.Metric]; d != nil {
				policy = d.Policy
			}
			if !policy.Accepts(u.Rule) {
				return nil, apperrors.Params("请先设置所选渠道的接收人")
			}
			c.Book.Configure(u.Rule, time.Now().UTC())
		}
		if u.Action == nil && c.Book.Version == u.Version {
			return s.Alerts(ctx)
		}
		err = s.alerts.Records.Write(ctx, rev, c.Book)
		if errors.Is(err, domain.ErrAlertConflict) {
			continue
		}
		if err != nil {
			return nil, apperrors.ServiceUnavailable("告警配置保存失败")
		}
		return s.Alerts(ctx)
	}
	return nil, apperrors.ObjectState("配置已更新，请重新打开规则后再保存")
}

func (s *Service) updatePolicy(ctx context.Context, b *domain.AlertBook, u facade.AlertUpdate) error {
	p := u.Policy
	if u.Inherit {
		p = b.Policy
	} else if err := p.Normalize(); err != nil {
		return apperrors.Params(err.Error())
	}
	matched := u.Metric == ""
	for _, m := range b.Monitors {
		k := m.Rule.Metric
		if u.Metric == k || u.Metric == "" && b.Overrides[k] == nil {
			matched = true
			if !p.Accepts(m.Rule) {
				return apperrors.Params("请保留「" + m.Rule.Title() + "」已启用的通知渠道，或先调整规则")
			}
		}
	}
	if !matched {
		return apperrors.Params("未知告警指标")
	}
	if err := s.alerts.validate(ctx, p); err != nil {
		return err
	}
	if u.Inherit {
		if b.Overrides[u.Metric] != nil {
			delete(b.Overrides, u.Metric)
			b.Version++
		}
		return nil
	}
	old := b.Delivery(u.Metric)
	if old != nil && reflect.DeepEqual(old.Policy, p) {
		return nil
	}
	b.Version++
	if old != nil {
		prev := *old.Policy
		prev.DigestSeconds = p.DigestSeconds
		if reflect.DeepEqual(&prev, p) {
			old.Policy.DigestSeconds = p.DigestSeconds
			return nil
		}
	}
	if u.Metric == "" {
		b.Policy = p
		b.RoutingRevision++
		b.Pending = nil
		b.NextEmail = time.Time{}
	} else {
		b.Pending = slices.DeleteFunc(b.Pending, func(e domain.AlertEvent) bool { return e.Metric == u.Metric })
		b.Overrides[u.Metric] = &domain.Delivery{Policy: p, RoutingRevision: b.Version}
	}
	return nil
}

// The compare-and-swap and Outbox writes share a transaction. Even if a
// scheduler lease expires, only the winner can publish the transition.
func (s *Service) EvaluateAlerts(ctx context.Context) error {
	c, rev, err := s.loadAlerts(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(c.Book.Monitors, func(m domain.Monitor) bool { return m.Rule.Enabled }) {
		return nil
	}
	now := time.Now().UTC()
	bounded, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	samples, _ := s.refresh.LatestRefresh(bounded, now)
	cancel()
	// LatestRefresh falls back to local windows during an outage. Sibling
	// instances stay unknown until fresh samples arrive, never falsely healthy.
	if samples == nil {
		samples = map[string][]refreshmetrics.Sample{}
	}
	if s.alerts.Ready != nil && slices.ContainsFunc(c.Book.Monitors, func(m domain.Monitor) bool { return m.Rule.Enabled && m.Rule.Metric == "outbox" }) {
		bounded, cancel := context.WithTimeout(ctx, time.Second)
		count, readErr := s.alerts.Ready(bounded)
		cancel()
		if readErr == nil {
			samples[domain.OutboxInstance] = []refreshmetrics.Sample{{At: now, Ready: &count}}
		}
	}
	wasActive := c.Book.Active()
	batches := c.Book.Evaluate(now, samples)
	if !wasActive && !c.Book.Active() && len(batches) == 0 {
		return nil
	}
	a := s.alerts
	err = a.Within(ctx, func(tx context.Context) error {
		if err := a.Records.Write(tx, rev, c.Book); err != nil {
			return err
		}
		for _, batch := range batches {
			batch.Key = fmt.Sprintf("alert-%d-%s-%s", rev+1, batch.Route, batch.Channel)
			taskCtx, trace := xcontext.EnsureContextTraceID(tx)
			id, err := a.Enqueue(taskCtx, batch)
			if err != nil {
				return err
			}
			c.Book.Link(batch, id, trace, now)
		}
		if len(batches) > 0 {
			return a.Records.Write(tx, rev+1, c.Book)
		}
		return nil
	})
	// Another scheduler (or an operator) may have committed after our read.
	// Only acknowledge a lost comparison after observing a newer durable revision.
	if errors.Is(err, domain.ErrAlertConflict) {
		_, current, readErr := s.loadAlerts(ctx)
		if readErr == nil && current > rev {
			return nil
		}
	}
	return err
}

func destination(p *domain.Policy, channel string) (notify.PublishRequest, string) {
	var r notify.PublishRequest
	if channel == "inbox" {
		ids := func(in []string) []int64 {
			out := make([]int64, 0, len(in))
			for _, x := range in {
				id, _ := strconv.ParseInt(x, 10, 64)
				out = append(out, id)
			}
			return out
		}
		r.Audience = notify.Audience{UserIDs: ids(p.Users), RoleIDs: ids(p.Roles)}
		return r, ""
	}
	d := map[string]domain.Destination{"email": p.Email, "feishu": p.Feishu, "wecom": p.Wecom}[channel]
	if strings.HasSuffix(d.Kind, "_WEBHOOK") {
		r.StaticRoutes = []notify.StaticRoute{{ConnectionRef: d.Code}}
	} else {
		for _, target := range d.Targets {
			k := notify.ExternalIdentityEmail
			switch channel {
			case "feishu":
				k = notify.ExternalIdentityFeishuOpenID
				if strings.HasPrefix(target, "oc_") {
					k = notify.ExternalIdentityFeishuChatID
				}
			case "wecom":
				k = notify.ExternalIdentityWeComUserID
			}
			r.ExternalRecipients = append(r.ExternalRecipients, notify.ExternalRecipient{ConnectionRef: d.Code, IdentityKind: k, Subject: target})
		}
	}
	return r, d.Kind
}

func (a *Alerts) validate(ctx context.Context, p *domain.Policy) error {
	for _, ch := range []string{"inbox", "email", "feishu", "wecom"} {
		if !p.Supports(ch) {
			continue
		}
		r, kind := destination(p, ch)
		if err := a.Validator.ValidateDestinations(ctx, r, kind); err != nil {
			return err
		}
	}
	return nil
}

// Resolve recipients only inside the worker. A previous revision must never
// send a queued message to a newly configured audience.
func (s *Service) DispatchAlert(ctx context.Context, b domain.AlertBatch) error {
	c, _, err := s.loadAlerts(ctx)
	if err != nil {
		return err
	}
	route := c.Book.Delivery(b.Route)
	if route == nil || route.RoutingRevision != b.RoutingRevision || !route.Policy.Supports(b.Channel) {
		return nil
	}
	if !c.Book.Filter(&b, time.Now().UTC()) {
		return nil
	}
	r, kind := destination(route.Policy, b.Channel)
	if err := s.alerts.Validator.ValidateDestinations(ctx, r, kind); err != nil {
		return err
	}
	r.EventKey = "observability.authorization"
	r.IdempotencyKey = b.Key
	r.Category = "SYSTEM"
	r.Priority = "NORMAL"
	r.Title = "运行告警 · 状态变更"
	r.Content = b.Content
	r.IncludeExternalContent = true
	r.DeepLink = "/system/observability?view=alerts"
	if b.Escalating() {
		r.Title = "运行告警 · 升级提醒"
	}
	if len(b.Items) == 1 && b.Items[0].ID != "" {
		r.DeepLink += "&incident=" + b.Items[0].ID
	}
	_, err = s.alerts.Notifications.Publish(ctx, r)
	return err
}
