package domain

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
)

func TestThresholdsAndValidation(t *testing.T) {
	b := DefaultAlerts()
	for _, m := range b.Monitors {
		r := m.Rule
		if r.Enabled || !r.Valid() {
			t.Fatal(r)
		}
		r.Enabled = true
		p := refreshmetrics.Sample{Peak: 9, Limit: 10, PoolPeak: 17, PoolLimit: 20, WaitMs: 500, WaitCount: 2, Requests: 100, Failed: 1}
		count := 100
		p.Ready = &count
		p.Window = &refreshmetrics.Window{HTTPCount: 20, HTTP5xx: 1, Endpoint: "GET /example", P99Ms: 1000, RedisChecked: true, RedisDown: true, SQLChecked: true, SQLPeakMs: 500}
		if x, ok := r.measure(p); !ok || x != r.Threshold {
			t.Fatalf("%s boundary: %v", r.Metric, x)
		}
		if _, ok := r.measure(refreshmetrics.Sample{}); ok {
			t.Fatal("no denominator")
		}
		for _, mutate := range []func(*Rule){
			func(x *Rule) { x.Metric = "unknown" }, func(x *Rule) { x.Threshold = 0 }, func(x *Rule) { x.Threshold = 0.001 },
			func(x *Rule) { x.Cooldown = 0 }, func(x *Rule) { x.Duration = 7 }, func(x *Rule) { x.Inbox = false },
		} {
			bad := r
			mutate(&bad)
			if bad.Valid() {
				t.Fatal(bad)
			}
		}
	}
}

func TestTwoNodesCooldownReplayRecovery(t *testing.T) {
	b := DefaultAlerts()
	base := time.Unix(100000, 0).UTC()
	r := b.Monitors[3].Rule
	r.Enabled, r.Email, r.Duration, r.Cooldown = true, true, 5, 60
	b.Configure(r, base)
	tick := func(sec int, a, d int64) []AlertBatch {
		now := base.Add(time.Duration(sec) * time.Second)
		points := map[string][]refreshmetrics.Sample{}
		for k, n := range map[string]int64{"a": a, "b": d} {
			if n >= 0 {
				points[k] = []refreshmetrics.Sample{{At: now, Requests: 100, Failed: n}}
			}
		}
		return b.Evaluate(now, points)
	}
	if len(tick(5, 2, 2))+len(tick(15, 2, 2)) > 0 {
		t.Fatal("gap must break duration")
	}
	if out := tick(20, 2, 2); len(out) != 1 || out[0].Channel != "inbox" {
		t.Fatal(out)
	}
	raw, _ := json.Marshal(b)
	b = AlertBook{}
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	if len(tick(20, 2, 2)) != 0 {
		t.Fatal("replay")
	}
	if out := tick(25, 1, -1); len(out) != 1 || out[0].Channel != "email" {
		t.Fatal(out)
	}
	if len(b.Events) != 1 {
		t.Fatal("missing node must not recover")
	}
	if len(tick(30, 0, 1)) != 1 || !b.Events[0].Recovery {
		t.Fatal("last node recovered")
	}
	for i := 35; i < 80; i += 5 {
		if len(tick(i, 2, 2)) != 0 {
			t.Fatal("cooldown", i)
		}
	}
	if len(tick(80, 2, 2)) != 1 || len(b.Events) != 3 {
		t.Fatal("persistent recurrence")
	}
	if out := tick(85, 2, 2); len(out) != 1 || out[0].Channel != "email" {
		t.Fatal(out)
	}
	if len(tick(150, 2, 2)) != 0 {
		t.Fatal("repeated active incident")
	}
	if len(tick(155, 0, 0)) != 1 {
		t.Fatal("recovery")
	}
	r.Enabled = false
	b.Configure(r, base.Add(156*time.Second))
	if len(tick(165, 2, 2)) != 0 {
		t.Fatal("disabled pending mail")
	}
}

func TestDigestAndChannelOptOut(t *testing.T) {
	b := DefaultAlerts()
	base := time.Unix(100000, 0)
	for _, m := range b.Monitors {
		r := m.Rule
		r.Enabled, r.Inbox, r.Email, r.Duration, r.Recovery = true, false, true, 5, false
		b.Configure(r, base)
	}
	for _, i := range []int{5, 10, 15, 20} {
		p := refreshmetrics.Sample{At: base.Add(time.Duration(i) * time.Second), Peak: 10, Limit: 10, PoolPeak: 9, PoolLimit: 10, WaitMs: 500, WaitCount: 1, Requests: 10, Failed: 1}
		if i == 20 {
			p.Peak, p.PoolPeak, p.WaitMs, p.Failed = 0, 0, 0, 0
		}
		out := b.Evaluate(p.At, map[string][]refreshmetrics.Sample{"one": {p}, "two": {p}})
		if i == 15 {
			if len(out) != 1 || out[0].Channel != "email" {
				t.Fatal(out)
			}
		} else if len(out) != 0 {
			t.Fatal(out)
		}
	}
	if len(b.Events) != 4 || len(b.Pending) != 0 {
		t.Fatal(b)
	}
}

func TestUpgradeAndIndependentDigests(t *testing.T) {
	b := DefaultAlerts()
	b.Monitors = b.Monitors[:4]
	b.Monitors[1].Rule.Threshold = 88
	b.Version = 7
	b.Upgrade()
	b.Upgrade()
	if len(b.Monitors) != 9 || b.Monitors[1].Rule.Threshold != 88 || b.Version != 7 {
		t.Fatal("upgrade")
	}
	b.Overrides["slowSQL"] = &Delivery{Policy: &Policy{DigestSeconds: 180}, RoutingRevision: 7}
	base := time.Unix(100000, 0)
	for _, m := range b.Monitors {
		r := m.Rule
		if r.Metric != "httpErrors" && r.Metric != "slowSQL" {
			continue
		}
		r.Enabled, r.Email, r.Inbox, r.Duration = true, true, false, 5
		b.Configure(r, base)
	}
	tick := func(sec int, bad bool) []AlertBatch {
		now := base.Add(time.Duration(sec) * time.Second)
		w := &refreshmetrics.Window{HTTPCount: 1, SQLChecked: true}
		if bad {
			w.HTTP5xx = 1
			w.SQLPeakMs = 501
		}
		return b.Evaluate(now, map[string][]refreshmetrics.Sample{"x": {{At: now, Window: w}}})
	}
	tick(5, true)
	tick(10, true)
	out := tick(15, true)
	if len(out) != 2 || out[0].Route != "" || out[1].Route != "slowSQL" || out[1].RoutingRevision != 7 || out[0].Content == out[1].Content {
		t.Fatal(out)
	}
	tick(20, false)
	if out = tick(75, false); len(out) != 1 || out[0].Route != "" {
		t.Fatal(out)
	}
	if out = tick(195, false); len(out) != 1 || out[0].Route != "slowSQL" {
		t.Fatal(out)
	}
}
