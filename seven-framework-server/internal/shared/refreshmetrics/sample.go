// Package refreshmetrics defines the aggregate samples shared by the recorder
// and observability snapshots. Samples contain no principals or request IDs.
package refreshmetrics

import "time"

// Window is present only in raw instance samples, never in dashboard rollups.
type Window struct {
	HTTPCount    int64
	HTTP5xx      int64
	P99Ms        float64
	Endpoint     string
	RedisChecked bool
	RedisDown    bool
	SQLChecked   bool
	SQLPeakMs    float64
}
type Sample struct {
	Window *Window `json:"window,omitempty"`
	Ready  *int    `json:"ready,omitempty"`

	At         time.Time `json:"at"`
	Limit      int       `json:"limit"`
	Active     int       `json:"active"`
	Peak       int       `json:"peak"`
	Queued     int       `json:"queued"`
	QueuePeak  int       `json:"queuePeak"`
	WaitCount  int64     `json:"waitCount"`
	WaitMs     float64   `json:"waitMs"`
	MaxWaitMs  float64   `json:"maxWaitMs"`
	Rejected   int64     `json:"rejected"`
	PoolLimit  int       `json:"poolLimit"`
	PoolActive int       `json:"poolActive"`
	PoolPeak   int       `json:"poolPeak"`
	PoolWaits  int64     `json:"poolWaits"`
	Requests   int64     `json:"requests"`
	Failed     int64     `json:"failed"`
}

// Add combines disjoint intervals in time order. Preserve gauges from the
// latest sample and raw totals for weighted means and success rates.
func (s *Sample) Add(next Sample) {
	next.Peak = max(next.Peak, s.Peak)
	next.QueuePeak = max(next.QueuePeak, s.QueuePeak)
	next.PoolPeak = max(next.PoolPeak, s.PoolPeak)
	next.WaitCount += s.WaitCount
	next.WaitMs += s.WaitMs
	next.MaxWaitMs = max(next.MaxWaitMs, s.MaxWaitMs)
	next.Rejected += s.Rejected
	next.PoolWaits += s.PoolWaits
	next.Requests += s.Requests
	next.Failed += s.Failed
	next.Window = nil
	next.Ready = nil
	*s = next
}
