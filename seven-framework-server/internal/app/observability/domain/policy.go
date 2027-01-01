package domain

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

var ErrAlertConflict = errors.New("alert state changed")

// Channel references are scoped Notification Center codes, never URLs or secrets.
type Destination struct {
	Code    string   `json:"code"`
	Kind    string   `json:"kind"`
	Targets []string `json:"targets"`
}

type Policy struct {
	Users         []string    `json:"users"`
	Roles         []string    `json:"roles"`
	Email         Destination `json:"email"`
	Feishu        Destination `json:"feishu"`
	Wecom         Destination `json:"wecom"`
	DigestSeconds int         `json:"digestSeconds"`
}

func (p Policy) Supports(channel string) bool {
	switch channel {
	case "inbox":
		return len(p.Users)+len(p.Roles) > 0
	case "email":
		return p.Email.Code != ""
	case "feishu":
		return p.Feishu.Code != ""
	case "wecom":
		return p.Wecom.Code != ""
	}
	return false
}

func (p Policy) Accepts(r Rule) bool {
	return !r.Enabled || (!r.Inbox || p.Supports("inbox")) && (!r.Email || p.Supports("email")) && (!r.Feishu || p.Supports("feishu")) && (!r.Wecom || p.Supports("wecom"))
}

func normalize(items []string, ids bool) ([]string, error) {
	if len(items) > 50 {
		return nil, errors.New("每组最多选择 50 个接收人")
	}
	out := []string{}
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || len(item) > 254 || strings.ContainsAny(item, "\r\n") {
			return nil, errors.New("接收人标识无效")
		}
		if ids {
			id, err := strconv.ParseInt(item, 10, 64)
			if err != nil || id <= 0 {
				return nil, errors.New("用户或角色编号无效")
			}
			item = strconv.FormatInt(id, 10)
		}
		out = append(out, item)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func (p *Policy) Normalize() error {
	if p.DigestSeconds < 60 || p.DigestSeconds > 3600 || p.DigestSeconds%60 != 0 {
		return errors.New("邮件汇总间隔应为 1 至 60 分钟")
	}
	var err error
	if p.Users, err = normalize(p.Users, true); err != nil {
		return err
	}
	if p.Roles, err = normalize(p.Roles, true); err != nil {
		return err
	}
	for _, option := range []struct {
		d     *Destination
		kinds []string
	}{
		{&p.Email, []string{"EMAIL"}}, {&p.Feishu, []string{"FEISHU_APP", "FEISHU_WEBHOOK"}}, {&p.Wecom, []string{"WECOM_APP", "WECOM_WEBHOOK"}},
	} {
		d := option.d
		d.Code = strings.TrimSpace(d.Code)
		if d.Code == "" {
			*d = Destination{}
			continue
		}
		if len(d.Code) > 64 || !slices.Contains(option.kinds, d.Kind) {
			return errors.New("请选择匹配的通知渠道")
		}
		if strings.HasSuffix(d.Kind, "_WEBHOOK") {
			d.Targets = nil
			continue
		}
		if d.Kind == "EMAIL" {
			for i, value := range d.Targets {
				d.Targets[i] = strings.ToLower(value)
			}
		}
		if d.Targets, err = normalize(d.Targets, false); err != nil {
			return err
		}
		if len(d.Targets) == 0 {
			return errors.New("已选择的通知连接需要至少一个接收人")
		}
	}
	return nil
}

// CheckPolicy preserves every enabled channel affected by this change.
func (b *AlertBook) CheckPolicy(metric string, p *Policy) error {
	matched := metric == ""
	for _, m := range b.Monitors {
		k := m.Rule.Metric
		if metric == k || metric == "" && b.Overrides[k] == nil {
			matched = true
			if !p.Accepts(m.Rule) {
				return errors.New("请保留「" + m.Rule.Title() + "」已启用的通知渠道，或先调整规则")
			}
		}
	}
	if !matched {
		return errors.New("未知告警指标")
	}
	return nil
}

// SetPolicy invalidates pending work only when its recipients have changed.
func (b *AlertBook) SetPolicy(metric string, p *Policy, inherit bool) {
	if inherit {
		if b.Overrides[metric] != nil {
			delete(b.Overrides, metric)
			b.Version++
		}
		return
	}
	old := b.Delivery(metric)
	if old != nil && reflect.DeepEqual(old.Policy, p) {
		return
	}
	b.Version++
	if old != nil {
		prev := *old.Policy
		prev.DigestSeconds = p.DigestSeconds
		if reflect.DeepEqual(&prev, p) {
			old.Policy.DigestSeconds = p.DigestSeconds
			return
		}
	}
	if metric == "" {
		b.Policy = p
		b.RoutingRevision++
		b.Pending = nil
		b.NextEmail = time.Time{}
	} else {
		b.Pending = slices.DeleteFunc(b.Pending, func(e AlertEvent) bool { return e.Metric == metric })
		b.Overrides[metric] = &Delivery{Policy: p, RoutingRevision: b.Version}
	}
}
