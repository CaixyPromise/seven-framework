package domain

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
)

type Rule struct {
	Feishu    bool    `json:"feishu"`
	Wecom     bool    `json:"wecom"`
	Metric    string  `json:"metric"`
	Enabled   bool    `json:"enabled"`
	Threshold float64 `json:"threshold"`
	Duration  int     `json:"duration"`
	Cooldown  int     `json:"cooldown"`
	Inbox     bool    `json:"inbox"`
	Email     bool    `json:"email"`
	Recovery  bool    `json:"recovery"`
}

var titles = map[string]string{"permits": "并发额度占用", "queue": "平均排队耗时", "pool": "连接池使用率", "success": "权限刷新成功率", "httpErrors": "HTTP 错误率", "p99": "接口 P99", "redis": "Redis 连接异常", "outbox": "Outbox 积压", "slowSQL": "数据库慢查询"}

func (r Rule) Title() string { return titles[r.Metric] }

func (r Rule) Valid() bool {
	limit := 100.
	switch r.Metric {
	case "queue", "p99", "slowSQL":
		limit = 60000
	case "outbox":
		limit = 1000000
		if r.Threshold != math.Trunc(r.Threshold) {
			return false
		}
	case "redis":
		if r.Threshold != 1 {
			return false
		}
	}
	return titles[r.Metric] != "" && r.Threshold >= 0.01 && r.Threshold <= limit && math.Abs(r.Threshold*100-math.Round(r.Threshold*100)) < 1e-8 &&
		r.Duration >= 5 && r.Duration <= 3600 && r.Duration%5 == 0 &&
		r.Cooldown >= 60 && r.Cooldown <= 86400 && r.Cooldown%60 == 0 && (!r.Enabled || r.Email || r.Inbox || r.Feishu || r.Wecom)
}

// A missing denominator is unknown, never evidence of recovery.
func (r Rule) measure(p refreshmetrics.Sample) (float64, bool) {
	switch r.Metric {
	case "httpErrors":
		if w := p.Window; w != nil && w.HTTPCount > 0 {
			return 100 * float64(w.HTTP5xx) / float64(w.HTTPCount), true
		}
	case "p99":
		if w := p.Window; w != nil && w.Endpoint != "" {
			return w.P99Ms, true
		}
	case "slowSQL":
		if w := p.Window; w != nil && w.SQLChecked {
			return w.SQLPeakMs, true
		}
	case "redis":
		if w := p.Window; w != nil && w.RedisChecked {
			if w.RedisDown {
				return 1, true
			}
			return 0, true
		}
	case "outbox":
		if p.Ready != nil {
			return float64(*p.Ready), true
		}
	case "permits":
		if p.Limit > 0 {
			return 100 * float64(p.Peak) / float64(p.Limit), true
		}
	case "pool":
		if p.PoolLimit > 0 {
			return 100 * float64(p.PoolPeak) / float64(p.PoolLimit), true
		}
	case "queue":
		if p.WaitCount > 0 {
			return p.WaitMs / float64(p.WaitCount), true
		}
	case "success":
		if p.Requests > 0 {
			return 100 * float64(p.Requests-p.Failed) / float64(p.Requests), true
		}
	}
	return 0, false
}

type Breach struct {
	Endpoint string    `json:"endpoint,omitempty"`
	Since    time.Time `json:"since"`
	Last     time.Time `json:"last"`
	Value    float64   `json:"value"`
	Firing   bool      `json:"firing"`
}
type Monitor struct {
	IncidentID string            `json:"incidentId,omitempty"`
	Rule       Rule              `json:"rule"`
	Nodes      map[string]Breach `json:"nodes"`
	Changed    time.Time         `json:"changed"`
	Until      time.Time         `json:"until"`
	Notified   bool              `json:"notified"`
}
type AlertEvent struct {
	IncidentID string    `json:"incidentId,omitempty"`
	Silent     bool      `json:"silent,omitempty"`
	Feishu     bool      `json:"feishu"`
	Wecom      bool      `json:"wecom"`
	At         time.Time `json:"at"`
	Metric     string    `json:"metric"`
	Text       string    `json:"text"`
	Recovery   bool      `json:"recovery"`
	Inbox      bool      `json:"inbox"`
	Email      bool      `json:"email"`
}
type AlertBook struct {
	Plans           map[string]ResponsePlan `json:"plans,omitempty"`
	Incidents       map[string]*Incident    `json:"incidents,omitempty"`
	Overrides       map[string]*Delivery    `json:"overrides,omitempty"`
	Policy          *Policy                 `json:"policy,omitempty"`
	RoutingRevision int                     `json:"routingRevision"`
	Version         int                     `json:"version"`
	Monitors        []Monitor               `json:"monitors"`
	Events          []AlertEvent            `json:"events"`
	Cursor          map[string]time.Time    `json:"cursor"`
	Pending         []AlertEvent            `json:"pending"`
	NextEmail       time.Time               `json:"nextEmail"`
}
type AlertBatch struct {
	Items           []BatchItem `json:"items,omitempty"`
	Route           string
	RoutingRevision int
	Channel         string
	Key             string
	Content         string
}

func DefaultAlerts() AlertBook {
	b := AlertBook{Policy: &Policy{DigestSeconds: 60}, Events: []AlertEvent{}, Cursor: map[string]time.Time{}}
	for _, r := range []Rule{
		{Metric: "permits", Threshold: 90}, {Metric: "queue", Threshold: 250}, {Metric: "pool", Threshold: 85}, {Metric: "success", Threshold: 99},
		{Metric: "httpErrors", Threshold: 5}, {Metric: "p99", Threshold: 1000}, {Metric: "redis", Threshold: 1}, {Metric: "outbox", Threshold: 100}, {Metric: "slowSQL", Threshold: 500},
	} {
		r.Duration, r.Cooldown, r.Inbox, r.Recovery = 30, 900, true, true
		b.Monitors = append(b.Monitors, Monitor{Rule: r, Nodes: map[string]Breach{}})
	}
	return b
}

// Extend previously sealed books without replacing existing incident state.
func (b *AlertBook) Upgrade() {
	if b.Plans == nil {
		b.Plans = map[string]ResponsePlan{}
	}
	if b.Overrides == nil {
		b.Overrides = map[string]*Delivery{}
	}
	if b.Cursor == nil {
		b.Cursor = map[string]time.Time{}
	}
	if len(b.Monitors) == len(titles) {
		return
	}
	for _, m := range DefaultAlerts().Monitors {
		if !slices.ContainsFunc(b.Monitors, func(x Monitor) bool { return x.Rule.Metric == m.Rule.Metric }) {
			b.Monitors = append(b.Monitors, m)
		}
	}
}
func (b *AlertBook) Configure(r Rule, now time.Time) {
	for i, m := range b.Monitors {
		if m.Rule.Metric != r.Metric || m.Rule == r {
			continue
		}
		b.closeIncident(&m, now, "规则变更，结束跟踪")
		b.Monitors[i] = Monitor{Rule: r, Changed: now, Until: m.Until, Nodes: map[string]Breach{}}
		pending := &b.Pending
		if d := b.Overrides[r.Metric]; d != nil {
			pending = &d.Pending
		}
		*pending = slices.DeleteFunc(*pending, func(e AlertEvent) bool {
			return e.Metric == r.Metric && (!r.Enabled || !r.Email || e.Recovery && !r.Recovery)
		})
		b.Version++
	}
}

func (m *Monitor) observe(id string, p refreshmetrics.Sample) {
	r := m.Rule
	if !r.Enabled || !p.At.After(m.Changed) {
		return
	}
	x, known := r.measure(p)
	n := m.Nodes[id]
	if !known {
		if !n.Firing {
			delete(m.Nodes, id)
		}
		return
	}
	breached := x >= r.Threshold
	if r.Metric == "success" {
		breached = x < r.Threshold
	}
	if !breached {
		delete(m.Nodes, id)
		return
	}
	if !n.Firing && (n.Since.IsZero() || p.At.Sub(n.Last) > 8*time.Second) {
		n.Since = p.At
	}
	if r.Metric == "p99" {
		n.Endpoint = p.Window.Endpoint
	}
	n.Value = x
	n.Last = p.At
	n.Firing = n.Firing || p.At.Sub(n.Since) >= time.Duration(r.Duration)*time.Second
	m.Nodes[id] = n
}

// Group incidents by rule. Two replicas crossing the same threshold share
// one opening notification and one recovery after the last one clears.
func (m *Monitor) transition(now time.Time) *AlertEvent {
	r := m.Rule
	if !r.Enabled {
		return nil
	}
	var nodes []string
	fresh := false
	expired := false
	for id, n := range m.Nodes {
		if !n.Firing {
			if now.Sub(n.Last) > 15*time.Second {
				delete(m.Nodes, id)
			}
			continue
		}
		// A retired node must not silence future incidents forever.
		if now.Sub(n.Last) > 24*time.Hour {
			delete(m.Nodes, id)
			expired = true
			continue
		}
		nodes = append(nodes, id)
		fresh = fresh || now.Sub(n.Last) < 10*time.Second
	}
	e := AlertEvent{At: now, Metric: r.Metric, Inbox: r.Inbox, Email: r.Email, Feishu: r.Feishu, Wecom: r.Wecom}
	if len(nodes) == 0 {
		if !m.Notified {
			return nil
		}
		m.Notified = false
		if expired || !r.Recovery {
			return nil
		}
		e.Recovery = true
		e.Text = titles[r.Metric] + "已恢复，触发告警的实例均已回到阈值内。"
		if r.Metric == "redis" {
			e.Text = "Redis 连接异常已恢复，相关实例均已通过连接探测。"
		}
		if r.Metric == "outbox" {
			e.Text = "Outbox 积压已恢复，待处理任务数已回到阈值内。"
		}
		return &e
	}
	if m.Notified || !fresh || now.Before(m.Until) {
		return nil
	}
	slices.Sort(nodes)
	id := nodes[0]
	for _, candidate := range nodes {
		if m.Nodes[candidate].Last.After(m.Nodes[id].Last) {
			id = candidate
		}
	}
	unit, cmp := "%", "≥"

	if r.Metric == "queue" || r.Metric == "slowSQL" || r.Metric == "p99" {
		unit = " ms"
	}
	if r.Metric == "success" {
		cmp = "<"
	}
	e.Text = fmt.Sprintf("%s · %s %.2f%s（阈值 %s %g%s），持续至少 %d 秒，共 %d 个实例。", titles[r.Metric], id, m.Nodes[id].Value, unit, cmp, r.Threshold, unit, r.Duration, len(nodes))
	switch r.Metric {
	case "redis":
		e.Text = fmt.Sprintf("Redis 连接异常 · %s 探测连续失败至少 %d 秒，共 %d 个实例。", id, r.Duration, len(nodes))
	case "p99":
		e.Text += " 路由 " + m.Nodes[id].Endpoint
	case "outbox":
		e.Text = fmt.Sprintf("Outbox 积压 · %d 条任务已到执行时间（阈值 ≥ %d 条），持续至少 %d 秒。", int(m.Nodes[id].Value), int(r.Threshold), r.Duration)
	}
	m.Notified = true
	m.Until = now.Add(time.Duration(r.Cooldown) * time.Second)
	return &e
}

// Evaluate ordered raw samples once. Snapshot gaps break pending durations;
// stopped nodes cannot turn an open incident into a false recovery.
func (b *AlertBook) Evaluate(now time.Time, samples map[string][]refreshmetrics.Sample) (batches []AlertBatch) {
	for id, points := range samples {
		for _, p := range points {
			if !p.At.After(b.Cursor[id]) || p.At.After(now) || now.Sub(p.At) > 20*time.Second {
				continue
			}
			b.Cursor[id] = p.At
			for i := range b.Monitors {
				if (b.Monitors[i].Rule.Metric == "outbox") == (id == OutboxInstance) {
					b.Monitors[i].observe(id, p)
				}
			}
		}
	}
	for id, at := range b.Cursor {
		if now.Sub(at) > 24*time.Hour {
			delete(b.Cursor, id)
		}
	}
	b.Pending = slices.DeleteFunc(b.Pending, func(e AlertEvent) bool { return b.Quiet(e.Metric, now) })
	for key, d := range b.Overrides {
		if b.Quiet(key, now) {
			d.Pending = nil
		}
	}
	shared := b.Delivery("")
	groups := map[string][]AlertEvent{}
	for i := range b.Monitors {
		e, extra := b.evaluateIncident(&b.Monitors[i], now)
		batches = append(batches, extra...)
		if e == nil {
			continue
		}
		route := ""
		if b.Overrides[e.Metric] != nil {
			route = e.Metric
		}
		groups[route] = append(groups[route], *e)
	}
	b.prune()
	batches = append(batches, shared.collect(now, "", groups[""])...)
	b.Pending, b.NextEmail = shared.Pending, shared.NextEmail
	for _, m := range b.Monitors {
		key := m.Rule.Metric
		if d := b.Overrides[key]; d != nil {
			batches = append(batches, d.collect(now, key, groups[key])...)
		}
	}
	// The book and these Outbox batches commit together. An event waiting
	// for an email digest has no task yet and must not start escalation.
	for _, batch := range batches {
		if batch.Escalating() {
			continue
		}
		for _, item := range batch.Items {
			if x := b.Incidents[item.ID]; x != nil && !item.Recovery && x.Announced == nil {
				x.Announced = &now
			}
		}
	}
	return batches
}

const OutboxInstance = "共享 Outbox"

type Delivery struct {
	Policy          *Policy      `json:"policy"`
	RoutingRevision int          `json:"routingRevision"`
	Pending         []AlertEvent `json:"pending"`
	NextEmail       time.Time    `json:"nextEmail"`
}

func (b *AlertBook) Delivery(key string) *Delivery {
	if metric, ok := strings.CutPrefix(key, escalationPrefix); ok {
		p := b.Plans[metric]
		if p.Escalation == nil {
			return nil
		}
		return &Delivery{Policy: p.Escalation, RoutingRevision: p.Revision}
	}
	if key != "" {
		return b.Overrides[key]
	}
	return &Delivery{Policy: b.Policy, RoutingRevision: b.RoutingRevision, Pending: b.Pending, NextEmail: b.NextEmail}
}

func (b *AlertBook) Active() bool {
	if len(b.Pending) > 0 {
		return true
	}
	for _, m := range b.Monitors {
		if len(m.Nodes) > 0 || m.Notified {
			return true
		}
		if d := b.Overrides[m.Rule.Metric]; d != nil && len(d.Pending) > 0 {
			return true
		}
	}
	return false
}

func (b *Delivery) collect(now time.Time, route string, events []AlertEvent) (batches []AlertBatch) {
	var inbox, feishu, wecom []AlertEvent
	for _, e := range events {
		if e.Inbox {
			inbox = append(inbox, e)
		}
		if e.Feishu {
			feishu = append(feishu, e)
		}
		if e.Wecom {
			wecom = append(wecom, e)
		}
		if e.Email {
			// Coalesce adjacent sampling ticks before the first mail.
			if !strings.HasPrefix(route, escalationPrefix) && len(b.Pending) == 0 && !now.Before(b.NextEmail) {
				b.NextEmail = now.Add(5 * time.Second)
			}
			b.Pending = append(b.Pending, e)
		}
	}
	appendBatch := func(channel string, events []AlertEvent) {
		// App messages have a bounded text field. Keep all metrics visible.
		var lines []string
		if channel == "feishu" || channel == "wecom" {
			lines = append(lines, now.UTC().Format("运行告警 · 01-02 15:04:05 UTC"))
			for _, e := range events {
				status := "告警"
				if strings.HasPrefix(route, escalationPrefix) {
					status = "升级"
				}
				if e.Recovery {
					status = "恢复"
				}
				lines = append(lines, status+" · "+titles[e.Metric])
			}
			lines = append(lines, "详情见可观测性中心 → 告警")
		} else {
			// Keep long digest windows within notification and mail storage limits.
			// Leave space for per-event references, JSON escaping and the task envelope (16 KiB).
			first, budget := len(events), 12<<10
			for first > 0 && len(events)-first < 100 {
				size := len(events[first-1].Text) + 160
				if size > budget {
					break
				}
				budget -= size
				first--
			}
			if first > 0 {
				lines = append(lines, fmt.Sprintf("共 %d 条变更，以下为最近 %d 条。", len(events), len(events)-first))
				events = events[first:]
			}
			for _, e := range events {
				lines = append(lines, e.At.UTC().Format("01-02 15:04:05 UTC")+"  "+strings.ReplaceAll(e.Text, "\n", " "))
			}
		}
		items := make([]BatchItem, 0, len(events))
		for _, e := range events {
			items = append(items, BatchItem{e.IncidentID, e.Metric, e.Recovery})
		}
		batches = append(batches, AlertBatch{Items: items, Route: route, RoutingRevision: b.RoutingRevision, Channel: channel, Content: strings.Join(lines, "\n")})
	}
	if len(feishu) > 0 {
		appendBatch("feishu", feishu)
	}
	if len(wecom) > 0 {
		appendBatch("wecom", wecom)
	}
	if len(inbox) > 0 {
		appendBatch("inbox", inbox)
	}
	if len(b.Pending) > 0 && !now.Before(b.NextEmail) {
		appendBatch("email", b.Pending)
		b.Pending = nil
		b.NextEmail = now.Add(time.Duration(b.Policy.DigestSeconds) * time.Second)
	}
	return
}
