package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
)

func TestIncidentSilentOpeningAndEscalation(t *testing.T) {
	base := time.Unix(1700000000, 0).UTC()
	b := DefaultAlerts()
	b.Upgrade()
	r := b.Monitors[0].Rule
	r.Enabled, r.Duration, r.Recovery, r.Cooldown = true, 5, false, 60
	b.Configure(r, base)
	at := func(n int) time.Time { return base.Add(time.Duration(n) * time.Second) }
	b.Plans[r.Metric] = ResponsePlan{Quiet: &Silence{Start: at(10), End: at(20)}, Delay: 5, Escalation: &Policy{Users: []string{"7"}, Email: Destination{Code: "smtp", Kind: "EMAIL"}}}
	tick := func(n int, peak int) []AlertBatch {
		return b.Evaluate(at(n), map[string][]refreshmetrics.Sample{"instance": {{At: at(n), Peak: peak, Limit: 10}}})
	}
	if len(tick(5, 10))+len(tick(10, 10))+len(tick(15, 10)) != 0 || !b.Events[0].Silent {
		t.Fatal("silent opening")
	}
	x := b.Incidents[b.Events[0].IncidentID]
	if rows := tick(20, 10); len(rows) != 1 || !strings.Contains(rows[0].Content, "静默结束") {
		t.Fatal(rows)
	}
	rows := tick(25, 10)
	if len(rows) != 2 || !rows[0].Escalating() || len(tick(30, 10)) != 0 {
		t.Fatal(rows)
	}
	if b.EscalationNeedsSample(rows[0], at(31)) || !b.EscalationNeedsSample(rows[0], at(40)) {
		t.Fatal("delayed escalation must wait for fresh evidence")
	}
	if !x.Acknowledge(at(31), "a") || x.Acknowledge(at(32), "b") || x.By != "a" || b.Filter(&rows[0], at(32)) {
		t.Fatal("stale escalation after ack")
	}
	if len(tick(35, 0)) != 0 || x.Closed == nil || b.Filter(&rows[1], at(35)) {
		t.Fatal("closed incident without recovery notification")
	}
	tick(85, 10)
	tick(90, 10)
	if b.Monitors[0].IncidentID == x.ID || x.Acknowledge(at(91), "c") {
		t.Fatal("old ack reached new incident")
	}
	if len(b.Evaluate(at(115), nil)) != 0 {
		t.Fatal("cannot escalate stale data")
	}
	r.Enabled = false
	b.Configure(r, at(120))
	if b.Incidents[b.Events[0].IncidentID].Closed == nil {
		t.Fatal("orphaned incident")
	}
}

func TestQueuedBatchSilenceDoesNotDropOtherRules(t *testing.T) {
	now := time.Now()
	b := DefaultAlerts()
	b.Upgrade()
	for i := range b.Monitors {
		b.Monitors[i].Rule.Enabled, b.Monitors[i].Rule.Feishu = true, true
	}
	d := b.Delivery("")
	rows := d.collect(now, "", []AlertEvent{
		{Metric: "queue", Text: "hidden", Inbox: true, Feishu: true},
		{Metric: "p99", Text: "visible", Inbox: true, Feishu: true},
	})
	b.Plans["queue"] = ResponsePlan{Quiet: &Silence{Start: now, End: now.Add(time.Minute)}}
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	for _, r := range rows {
		if !b.Filter(&r, now) || len(r.Items) != 1 || r.Items[0].Metric != "p99" || strings.Contains(r.Content, "hidden") || strings.Contains(r.Content, "排队") {
			t.Fatal(r)
		}
	}
}

func TestRetainOpenIncidentAcrossHistoryLimit(t *testing.T) {
	b := DefaultAlerts()
	active := &Incident{ID: "open"}
	b.Incidents = map[string]*Incident{"open": active}
	for i := range 110 {
		at := time.Unix(int64(i), 0)
		id := at.String()
		b.Incidents[id] = &Incident{ID: id, Closed: &at}
	}
	b.prune()
	if len(b.Incidents) != 100 || b.Incidents["open"] != active {
		t.Fatal("active incident lost")
	}
}

func TestEmailDigestStartsEscalationOnlyWhenQueued(t *testing.T) {
	base := time.Unix(1700000000, 0).UTC()
	at := func(n int) time.Time { return base.Add(time.Duration(n) * time.Second) }
	for _, recoverEarly := range []bool{false, true} {
		b := DefaultAlerts()
		b.Upgrade()
		r := b.Monitors[0].Rule
		r.Enabled, r.Email, r.Inbox, r.Duration = true, true, false, 5
		b.Configure(r, base)
		b.NextEmail = at(30)
		b.Plans[r.Metric] = ResponsePlan{Delay: 5, Escalation: &Policy{Users: []string{"7"}}}
		for n := 5; n <= 45; n += 5 {
			peak := 10
			if recoverEarly && n >= 20 {
				peak = 0
			}
			rows := b.Evaluate(at(n), map[string][]refreshmetrics.Sample{"a": {{At: at(n), Limit: 10, Peak: peak}}})
			switch {
			case n == 30:
				if len(rows) != 1 || rows[0].Channel != "email" || len(rows[0].Items) != 1 && !recoverEarly {
					t.Fatalf("unexpected digest: %+v", rows)
				}
				if recoverEarly && (len(rows[0].Items) != 2 || !rows[0].Items[1].Recovery) {
					t.Fatal("lost recovery while waiting for digest", rows)
				}
			case !recoverEarly && n == 35:
				if len(rows) != 1 || !rows[0].Escalating() {
					t.Fatal("expected a single escalation after the first digest", rows)
				}
			default:
				if len(rows) != 0 {
					t.Fatalf("unexpected notification at %ds: %+v", n, rows)
				}
			}
		}
	}
}

func TestQueuedDigestRechecksEachRuleBeforeDispatch(t *testing.T) {
	now := time.Now().UTC()
	b := DefaultAlerts()
	b.Upgrade()
	for i := range b.Monitors {
		b.Monitors[i].Rule.Enabled = true
	}
	d := b.Delivery("")
	rows := d.collect(now, "", []AlertEvent{
		{Metric: "permits", Text: "private", Inbox: true},
		{Metric: "pool", Text: "disabled", Inbox: true},
		{Metric: "success", Text: "opted-out", Inbox: true},
		{Metric: "queue", Text: "current", Inbox: true},
	})
	b.Overrides["permits"] = &Delivery{Policy: &Policy{Users: []string{"9"}}}
	b.Monitors[2].Rule.Enabled = false
	b.Monitors[3].Rule.Inbox = false
	if !b.Filter(&rows[0], now) || len(rows[0].Items) != 1 || rows[0].Items[0].Metric != "queue" ||
		!strings.HasSuffix(rows[0].Content, "current") || strings.Contains(rows[0].Content, "\n") {
		t.Fatalf("old default recipients would see obsolete entries: %+v", rows)
	}
}
