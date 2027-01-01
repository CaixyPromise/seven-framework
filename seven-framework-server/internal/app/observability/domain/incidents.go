package domain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Silence struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func (s *Silence) Active(now time.Time) bool {
	return s != nil && !now.Before(s.Start) && now.Before(s.End)
}

type ResponsePlan struct {
	Quiet      *Silence `json:"quiet,omitempty"`
	Delay      int      `json:"delay"`
	Escalation *Policy  `json:"escalation,omitempty"`
	Revision   int      `json:"revision"`
}

type Incident struct {
	ID        string     `json:"id"`
	Rule      Rule       `json:"rule"`
	Opened    time.Time  `json:"opened"`
	Announced *time.Time `json:"announced,omitempty"`
	// Only a silent opening is eligible for a reminder when silence ends.
	WaitingForSilence bool              `json:"waitingForSilence,omitempty"`
	Ack               *time.Time        `json:"ack,omitempty"`
	By                string            `json:"by,omitempty"`
	Escalated         *time.Time        `json:"escalated,omitempty"`
	Closed            *time.Time        `json:"closed,omitempty"`
	Reason            string            `json:"reason,omitempty"`
	Nodes             map[string]Breach `json:"nodes"`
	History           []Step            `json:"history"`
	Tasks             []TaskRef         `json:"tasks,omitempty"`
}

type Step struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}
type TaskRef struct {
	TraceID string    `json:"traceId"`
	At      time.Time `json:"at"`
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Channel string    `json:"channel"`
}

func (x *Incident) record(now time.Time, text string) {
	x.History = append(x.History, Step{now, text})
	if len(x.History) > 40 {
		x.History = append(x.History[:1], x.History[2:]...)
	}
}

func (x *Incident) Acknowledge(now time.Time, actor string) bool {
	if x == nil || x.Closed != nil || x.Ack != nil {
		return false
	}
	x.By = actor
	x.Ack = &now
	x.record(now, actor+" 已确认并接手")
	return true
}

func (b *AlertBook) closeIncident(m *Monitor, now time.Time, reason string) {
	if x := b.Incidents[m.IncidentID]; x != nil {
		x.Closed = &now
		x.Reason = reason
		x.record(now, reason)
	}
	m.IncidentID = ""
}

func (b *AlertBook) remember(e AlertEvent) {
	b.Events = append([]AlertEvent{e}, b.Events...)
	b.Events = b.Events[:min(len(b.Events), 100)]
}

func (b *AlertBook) Quiet(metric string, now time.Time) bool {
	return b.Plans[metric].Quiet.Active(now)
}

func (m *Monitor) freshBreach(now time.Time) bool {
	for _, node := range m.Nodes {
		if node.Firing && now.Sub(node.Last) < 10*time.Second {
			return true
		}
	}
	return false
}

// Escalations can be queued for longer than a sampling window. Use the
// current monitor, never the immutable snapshot from the incident opening.
func (b *AlertBook) EscalationNeedsSample(batch AlertBatch, now time.Time) bool {
	if !batch.Escalating() {
		return false
	}
	for _, item := range batch.Items {
		if !slices.ContainsFunc(b.Monitors, func(m Monitor) bool {
			return m.Rule.Metric == item.Metric && m.IncidentID == item.ID && m.freshBreach(now)
		}) {
			return true
		}
	}
	return false
}

const escalationPrefix = "escalate:"

func (b *AlertBook) evaluateIncident(m *Monitor, now time.Time) (*AlertEvent, []AlertBatch) {
	r := m.Rule
	metric := r.Metric
	plan := b.Plans[metric]
	silent := plan.Quiet.Active(now)
	expired := false
	for _, n := range m.Nodes {
		expired = expired || n.Firing && now.Sub(n.Last) > 24*time.Hour
	}
	x := b.Incidents[m.IncidentID]
	e := m.transition(now)
	if !m.Notified {
		if x != nil {
			reason := "指标已恢复"
			if expired {
				reason = "实例采样过期，结束跟踪"
			}
			b.closeIncident(m, now, reason)
			if e != nil {
				e.IncidentID = x.ID
				e.Silent = silent || x.WaitingForSilence
			}
		}
		if e != nil {
			b.remember(*e)
			if e.Silent {
				return nil, nil
			}
		}
		return e, nil
	}
	if e != nil {
		x = &Incident{ID: uuid.NewString(), Rule: r, Opened: now, Nodes: maps.Clone(m.Nodes)}
		for k, n := range x.Nodes {
			if !n.Firing {
				delete(x.Nodes, k)
			}
		}
		if b.Incidents == nil {
			b.Incidents = map[string]*Incident{}
		}
		b.Incidents[x.ID] = x
		m.IncidentID = x.ID
		e.IncidentID = x.ID
		e.Silent = silent
		x.record(now, e.Text)
		b.remember(*e)
		if silent {
			x.WaitingForSilence = true
			x.record(now, "静默期间触发，暂不通知")
			return nil, nil
		}
		return e, nil
	}
	// A quiet period discards unsent digest entries. Re-evaluate the opening
	// from fresh samples after silence instead of escalating a discarded email.
	if silent && x != nil && x.Announced == nil {
		x.WaitingForSilence = true
	}
	// Legacy open incidents have already sent their first notification.
	if x == nil || silent || !m.freshBreach(now) || x.Ack != nil {
		return nil, nil
	}
	if x.WaitingForSilence {
		// Rebuild the message with fresh measurements, without bypassing the next cooldown.
		copy := *m
		copy.Notified = false
		copy.Until = time.Time{}
		e = copy.transition(now)
		if e == nil {
			return nil, nil
		}
		e.IncidentID = x.ID
		e.Text = "静默结束，异常仍在持续 · " + e.Text
		x.WaitingForSilence = false
		x.record(now, e.Text)
		m.Until = copy.Until
		return e, nil
	}
	if x.Announced == nil || x.Escalated != nil || plan.Delay <= 0 || plan.Escalation == nil || now.Sub(*x.Announced) < time.Duration(plan.Delay)*time.Second {
		return nil, nil
	}
	x.Escalated = &now
	p := plan.Escalation
	msg := fmt.Sprintf("升级提醒 · %s 持续异常，首次提醒后 %d 秒仍未确认。", r.Title(), int(now.Sub(*x.Announced).Seconds()))
	x.record(now, msg)
	event := AlertEvent{IncidentID: x.ID, At: now, Metric: metric, Text: msg, Inbox: p.Supports("inbox"), Email: p.Supports("email"), Feishu: p.Supports("feishu"), Wecom: p.Supports("wecom")}
	return nil, b.Delivery(escalationPrefix+metric).collect(now, escalationPrefix+metric, []AlertEvent{event})
}

// Keep active incidents even when they outlive the recent events list.
func (b *AlertBook) prune() {
	if len(b.Incidents) <= 100 {
		return
	}
	var closed []*Incident
	for _, x := range b.Incidents {
		if x.Closed != nil {
			closed = append(closed, x)
		}
	}
	slices.SortFunc(closed, func(a, c *Incident) int { return a.Closed.Compare(*c.Closed) })
	for _, x := range closed {
		if len(b.Incidents) <= 100 {
			break
		}
		delete(b.Incidents, x.ID)
	}
}

type BatchItem struct {
	ID       string `json:"id"`
	Metric   string `json:"metric"`
	Recovery bool   `json:"recovery,omitempty"`
}

func (b AlertBatch) Escalating() bool { return strings.HasPrefix(b.Route, escalationPrefix) }

func (b *AlertBook) Link(batch AlertBatch, id, trace string, now time.Time) {
	for _, item := range batch.Items {
		x := b.Incidents[item.ID]
		if x == nil {
			continue
		}
		kind := "触发"
		if item.Recovery {
			kind = "恢复"
		} else if batch.Escalating() {
			kind = "升级"
		}
		x.Tasks = append(x.Tasks, TaskRef{ID: id, Kind: kind, Channel: batch.Channel, TraceID: trace, At: now})
	}
}

func (b *AlertBook) acceptsItem(batch *AlertBatch, item BatchItem, now time.Time) bool {
	if b.Quiet(item.Metric, now) {
		return false
	}
	if batch.Escalating() {
		x := b.Incidents[item.ID]
		return x != nil && x.Ack == nil && x.Closed == nil && batch.Route == escalationPrefix+item.Metric
	}
	// An override changes just one rule without advancing the default route's revision.
	route := ""
	if b.Overrides[item.Metric] != nil {
		route = item.Metric
	}
	if batch.Route != route {
		return false
	}
	for _, m := range b.Monitors {
		r := m.Rule
		if r.Metric == item.Metric && r.Enabled && (!item.Recovery || r.Recovery) {
			return batch.Channel == "inbox" && r.Inbox || batch.Channel == "email" && r.Email ||
				batch.Channel == "feishu" && r.Feishu || batch.Channel == "wecom" && r.Wecom
		}
	}
	return false
}

// Recheck queued deliveries without dropping other rules in the same digest.
// Each item corresponds to one line between optional header and footer lines.
func (b *AlertBook) Filter(batch *AlertBatch, now time.Time) bool {
	if len(batch.Items) == 0 {
		return true
	}
	lines := strings.Split(batch.Content, "\n")
	start := 0
	if len(lines) > len(batch.Items) {
		start = 1
	}
	if len(lines) < start+len(batch.Items) {
		return false
	}
	out := lines[:start]
	keep := batch.Items[:0]
	for i, item := range batch.Items {
		if !b.acceptsItem(batch, item, now) {
			continue
		}
		out = append(out, lines[start+i])
		keep = append(keep, item)
	}
	batch.Content = strings.Join(append(out, lines[start+len(batch.Items):]...), "\n")
	batch.Items = keep
	return len(keep) > 0
}

func (p *ResponsePlan) Change(kind, metric string, quiet *Silence, delay int, escalation *Policy, now time.Time) error {
	if titles[metric] == "" {
		return errors.New("未知告警指标")
	}
	switch kind {
	case "silence":
		if q := quiet; q != nil && (q.Start.IsZero() || !q.Start.Before(q.End) || !now.Before(q.End) || q.End.Sub(q.Start) > 30*24*time.Hour) {
			return errors.New("请选择未结束且不超过 30 天的静默时段")
		}
		p.Quiet = quiet
	case "escalation":
		if delay == 0 && escalation == nil {
			p.Delay, p.Escalation = 0, nil
			return nil
		}
		if delay < 5 || delay > 86400 || delay%5 != 0 || escalation == nil {
			return errors.New("升级等待应为 5 秒至 24 小时，按 5 秒递增")
		}
		escalation.DigestSeconds = 60
		if err := escalation.Normalize(); err != nil {
			return err
		}
		if !escalation.Supports("inbox") && !escalation.Supports("email") && !escalation.Supports("feishu") && !escalation.Supports("wecom") {
			return errors.New("请指定升级接收人")
		}
		p.Delay, p.Escalation = delay, escalation
	default:
		return errors.New("未知告警操作")
	}
	return nil
}

func (b *AlertBook) ApplyPlan(metric string, p ResponsePlan, now time.Time, actor, kind string) {
	b.Version++
	if kind == "escalation" {
		p.Revision = b.Version
	}
	b.Plans[metric] = p
	text := "已关闭升级通知"
	if kind == "silence" {
		text = "已取消静默"
		if p.Quiet != nil {
			text = "已设置静默 " + p.Quiet.Start.UTC().Format(time.RFC3339) + " 至 " + p.Quiet.End.UTC().Format(time.RFC3339)
		}
	} else if p.Delay > 0 {
		text = fmt.Sprintf("已设置 %d 秒未确认后升级", p.Delay)
	}
	for _, x := range b.Incidents {
		if x.Rule.Metric == metric && x.Closed == nil {
			x.record(now, actor+" "+text)
		}
	}
}
