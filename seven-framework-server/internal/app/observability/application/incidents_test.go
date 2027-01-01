package application

import (
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/facade"
)

func TestResponsePlanValidationAndIsolation(t *testing.T) {
	now := time.Now()
	svc := &Service{alerts: &Alerts{Validator: policyValidator{}}}
	b := domain.DefaultAlerts()
	b.Upgrade()
	p := &domain.Policy{Users: []string{"9", "9"}}
	apply := func(a facade.AlertAction) error {
		_, err := svc.respond(t.Context(), &b, facade.AlertUpdate{Actor: "test", Metric: "queue", Action: &a}, now)
		return err
	}
	for _, a := range []facade.AlertAction{
		{Kind: "silence", Quiet: &domain.Silence{Start: now, End: now}},
		{Kind: "ack", IncidentID: "missing"},
		{Kind: "escalation", Delay: 10, Escalation: &domain.Policy{}},
		{Kind: "escalation", Delay: 11, Escalation: p},
	} {
		if apply(a) == nil || b.Version != 0 {
			t.Fatal(a)
		}
	}
	if err := apply(facade.AlertAction{Kind: "escalation", Delay: 60, Escalation: p}); err != nil {
		t.Fatal(err)
	}
	if err := apply(facade.AlertAction{Kind: "silence", Quiet: &domain.Silence{Start: now, End: now.Add(time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	plan := b.Plans["queue"]
	if b.Version != 2 || plan.Revision != 1 || plan.Delay != 60 || len(plan.Escalation.Users) != 1 || !b.Quiet("queue", now) || b.Quiet("p99", now) {
		t.Fatal(plan)
	}
}
