package facade

import (
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
	"time"
)

type RefreshInstance struct {
	ID     string                `json:"id"`
	Stale  bool                  `json:"stale"`
	Sample refreshmetrics.Sample `json:"sample"`
}
type RefreshVO struct {
	GeneratedAt time.Time               `json:"generatedAt"`
	Shared      bool                    `json:"shared"`
	Instances   []RefreshInstance       `json:"instances"`
	Interval    int                     `json:"interval"`
	Trend       []refreshmetrics.Sample `json:"trend"`
}
