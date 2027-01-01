package application

import (
	"context"
	"encoding/json"
	notify "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/facade"

	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/facade"
)

type alertRows struct {
	mu       sync.Mutex
	revision int
	data     []byte
	barrier  *sync.WaitGroup
}

func (r *alertRows) Read(_ context.Context, dst *domain.AlertBook) (int, error) {
	r.mu.Lock()
	rev, data, barrier := r.revision, r.data, r.barrier
	r.mu.Unlock()
	if barrier != nil && rev == 1 {
		barrier.Done()
		barrier.Wait()
	}
	if rev == 0 {
		return 0, nil
	}
	return rev, json.Unmarshal(data, dst)
}

func (r *alertRows) Write(_ context.Context, prev int, x *domain.AlertBook) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revision != prev {
		return domain.ErrAlertConflict
	}
	data, err := json.Marshal(x)
	if err == nil {
		r.data = data
		r.revision++
	}
	return err
}

func TestOverlappingEvaluationsCommitOnlyOnce(t *testing.T) {
	ctx := t.Context()
	records := &alertRows{}
	a := &Alerts{Records: records, Within: func(ctx context.Context, f func(context.Context) error) error { return f(ctx) }}
	var sent atomic.Int32
	a.Enqueue = func(_ context.Context, b domain.AlertBatch) (string, error) { sent.Add(1); return b.Key, nil }
	service := &Service{alerts: a}
	c, err := service.Alerts(ctx)
	if err != nil || c.Book.Version != 0 {
		t.Fatal(err)
	}
	rule := c.Book.Monitors[0].Rule
	rule.Enabled = true
	rule.Duration = 5
	now := time.Now().UTC()
	c.Book.Configure(rule, now.Add(-time.Minute))
	if err := records.Write(ctx, 0, c.Book); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateAlert(ctx, facade.AlertUpdate{Rule: rule, Version: 0}); err == nil {
		t.Fatal("stale editor allowed")
	}
	records.barrier = &sync.WaitGroup{}
	records.barrier.Add(2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			s := &Service{alerts: a, refresh: refreshStoreStub{"a": {{At: now.Add(-5 * time.Second), Limit: 10, Peak: 10}, {At: now, Limit: 10, Peak: 10}}}}
			if err := s.EvaluateAlerts(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if sent.Load() != 1 {
		t.Fatalf("queued %d notifications", sent.Load())
	}
}

func TestChangedPolicyDiscardsStaleDispatch(t *testing.T) {
	ctx := t.Context()
	rows := &alertRows{}
	book := domain.DefaultAlerts()
	book.Policy.Users = []string{"17"}
	book.RoutingRevision = 3
	if err := rows.Write(ctx, 0, &book); err != nil {
		t.Fatal(err)
	}
	svc := &Service{alerts: &Alerts{Records: rows}}
	if err := svc.DispatchAlert(ctx, domain.AlertBatch{RoutingRevision: 2, Channel: "inbox"}); err != nil {
		t.Fatal(err)
	}
}

type policyValidator struct{}

type publishedAlerts struct{ count int }

func (p *publishedAlerts) Publish(context.Context, notify.PublishRequest) (*notify.PublishReceipt, error) {
	p.count++
	return &notify.PublishReceipt{}, nil
}

func TestEscalationRetryRequiresLiveIncidentAndFreshBreach(t *testing.T) {
	ctx := t.Context()
	rows, notices := &alertRows{}, &publishedAlerts{}
	s := &Service{alerts: &Alerts{Records: rows, Notifications: notices, Validator: policyValidator{}}}
	b := domain.DefaultAlerts()
	b.Upgrade()
	now := time.Now().UTC()
	m := &b.Monitors[0]
	m.Rule.Enabled = true
	m.IncidentID = "incident"
	b.Incidents = map[string]*domain.Incident{"incident": {ID: "incident", Rule: m.Rule, Escalated: &now}}
	b.Plans[m.Rule.Metric] = domain.ResponsePlan{Delay: 5, Escalation: &domain.Policy{Users: []string{"7"}}}
	batch := domain.AlertBatch{Route: "escalate:" + m.Rule.Metric, Channel: "inbox", Content: "alert",
		Items: []domain.BatchItem{{ID: m.IncidentID, Metric: m.Rule.Metric}}}
	m.Nodes["node"] = domain.Breach{Firing: true, Last: now.Add(-time.Minute)}
	check := func(rev int, retry bool, want int) {
		t.Helper()
		if err := rows.Write(ctx, rev, &b); err != nil {
			t.Fatal(err)
		}
		if err := s.DispatchAlert(ctx, batch); (err != nil) != retry || notices.count != want {
			t.Fatalf("retry, deliveries: %v, %d", err, notices.count)
		}
	}
	check(0, true, 0)
	m.Nodes["node"] = domain.Breach{Firing: true, Last: now}
	check(1, false, 1)
	b.Incidents["incident"].Acknowledge(now, "owner")
	check(2, false, 1)
}

func (policyValidator) ValidateDestinations(context.Context, notify.PublishRequest, string) error {
	return nil
}

func TestPolicyOverridesIsolateRecipientsAndRevision(t *testing.T) {
	svc := &Service{alerts: &Alerts{Validator: policyValidator{}}}
	ctx := t.Context()
	b := domain.DefaultAlerts()
	b.Upgrade()
	change := func(key, user string, seconds int) {
		t.Helper()
		if err := svc.updatePolicy(ctx, &b, facade.AlertUpdate{Metric: key, Policy: &domain.Policy{Users: []string{user}, DigestSeconds: seconds}}); err != nil {
			t.Fatal(err)
		}
	}
	change("", "7", 60)
	b.Pending = []domain.AlertEvent{{Metric: "slowSQL"}, {Metric: "redis"}}
	change("slowSQL", "9", 120)
	if len(b.Pending) != 1 || b.Pending[0].Metric != "redis" {
		t.Fatal("wrong pending digest")
	}
	d := b.Overrides["slowSQL"]
	d.Pending = []domain.AlertEvent{{Metric: "slowSQL"}}
	old := d.RoutingRevision
	change("", "8", 60)
	change("slowSQL", "9", 300)
	if b.Policy.Users[0] != "8" || b.Policy.DigestSeconds != 60 || d.Policy.Users[0] != "9" || d.Policy.DigestSeconds != 300 || len(d.Pending) != 1 || d.RoutingRevision != old {
		t.Fatal("policies crossed or digest lost")
	}
	change("slowSQL", "10", 300)
	if b.Overrides["slowSQL"].RoutingRevision == old || len(b.Overrides["slowSQL"].Pending) != 0 {
		t.Fatal("stale route retained")
	}
	if err := svc.updatePolicy(ctx, &b, facade.AlertUpdate{Metric: "slowSQL", Inherit: true}); err != nil || b.Overrides["slowSQL"] != nil {
		t.Fatal("failed to inherit", err)
	}
}
