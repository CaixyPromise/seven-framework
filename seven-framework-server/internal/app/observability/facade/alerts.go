package facade

import "time"
import "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/domain"

type AlertUpdate struct {
	Action  *AlertAction   `json:"action,omitempty"`
	Actor   string         `json:"-"`
	Metric  string         `json:"metric"`
	Inherit bool           `json:"inherit"`
	Policy  *domain.Policy `json:"policy"`
	Version int            `json:"version"`
	Rule    domain.Rule    `json:"rule"`
}
type AlertCenter struct {
	Sampling bool              `json:"sampling"`
	Book     *domain.AlertBook `json:"book"`
}

type AlertAction struct {
	Kind       string          `json:"kind"`
	IncidentID string          `json:"incidentId"`
	Quiet      *domain.Silence `json:"quiet"`
	Delay      int             `json:"delay"`
	Escalation *domain.Policy  `json:"escalation"`
}
type TaskProgress struct {
	Status  string    `json:"status"`
	Retries int       `json:"retries"`
	Next    time.Time `json:"next,omitzero"`
	Updated time.Time `json:"updated,omitzero"`
}
