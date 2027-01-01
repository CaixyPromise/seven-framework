package metrics

import (
	"database/sql"
	"sync"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
	"github.com/prometheus/client_golang/prometheus"
)

// Refresh records admission pressure and the outcome of each current-user
// or menu read. No exporter or cache call runs on the request path.
type Refresh struct {
	http          httpWindow
	mu            sync.Mutex
	sample        refreshmetrics.Sample
	previousWaits int64
	lastPoolRead  time.Time
	db            *sql.DB
	delay         prometheus.Histogram
	outcomes      *prometheus.CounterVec
	rejected      prometheus.Counter
}

func newRefresh(reg *prometheus.Registry, db *sql.DB) *Refresh {
	r := &Refresh{db: db,
		delay:    prometheus.NewHistogram(prometheus.HistogramOpts{Name: "authorization_admission_wait_seconds", Help: "Time waiting for a shared authorization permit.", Buckets: []float64{.0001, .001, .005, .01, .025, .05, .1, .25, .5, 1, 2, 3}}),
		outcomes: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "authorization_refresh_requests_total", Help: "Current user and menu reads by business result."}, []string{"result"}),
		rejected: prometheus.NewCounter(prometheus.CounterOpts{Name: "authorization_admission_rejections_total", Help: "Timed out or cancelled permit acquisitions."})}
	reg.MustRegister(r.delay, r.outcomes, r.rejected)
	for key, get := range map[string]func() int{
		"limit":  func() int { return r.sample.Limit },
		"active": func() int { return r.sample.Active },
		"queued": func() int { return r.sample.Queued },
	} {
		reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "authorization_admission_" + key, Help: "Shared authorization permits: " + key + "."}, func() float64 { r.mu.Lock(); defer r.mu.Unlock(); return float64(get()) }))
	}
	if db != nil {
		reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "datasource_pool_utilization_ratio", Help: "In-use connections divided by configured capacity."}, func() float64 {
			st := db.Stats()
			if st.MaxOpenConnections <= 0 {
				return 0
			}
			return float64(st.InUse) / float64(st.MaxOpenConnections)
		}))
	}
	return r
}
func (r *Refresh) SetLimit(limit int) {
	if r != nil {
		r.mu.Lock()
		r.sample.Limit = limit
		r.mu.Unlock()
	}
}
func (r *Refresh) Queue() {
	if r != nil {
		r.mu.Lock()
		r.sample.Queued++
		r.sample.QueuePeak = max(r.sample.QueuePeak, r.sample.Queued)
		r.mu.Unlock()
	}
}
func (r *Refresh) Admit(queued bool, elapsed time.Duration, granted bool) {
	if r == nil {
		return
	}
	r.delay.Observe(elapsed.Seconds())
	r.mu.Lock()
	defer r.mu.Unlock()
	if queued {
		r.sample.Queued--
	}
	ms := float64(elapsed) / float64(time.Millisecond)
	r.sample.WaitCount++
	r.sample.WaitMs += ms
	r.sample.MaxWaitMs = max(r.sample.MaxWaitMs, ms)
	if granted {
		r.sample.Active++
		r.sample.Peak = max(r.sample.Peak, r.sample.Active)
	} else {
		r.sample.Rejected++
		r.rejected.Inc()
	}
	r.readPool(time.Now(), false)
}
func (r *Refresh) Release() {
	if r != nil {
		r.mu.Lock()
		r.sample.Active--
		r.mu.Unlock()
	}
}
func (r *Refresh) Result(ok bool) {
	if r == nil {
		return
	}
	state := "success"
	r.mu.Lock()
	r.sample.Requests++
	if !ok {
		r.sample.Failed++
		state = "failure"
	}
	r.mu.Unlock()
	r.outcomes.WithLabelValues(state).Inc()
}
func (r *Refresh) readPool(now time.Time, force bool) {
	if r.db == nil || (!force && now.Sub(r.lastPoolRead) < 25*time.Millisecond) {
		return
	}
	stats := r.db.Stats()
	r.lastPoolRead = now
	r.sample.PoolActive = stats.InUse
	r.sample.PoolLimit = stats.MaxOpenConnections
	r.sample.PoolPeak = max(r.sample.PoolPeak, stats.InUse)
	r.sample.PoolWaits = max(0, stats.WaitCount-r.previousWaits)
	if force {
		r.previousWaits = stats.WaitCount
	}
}

// Cut is called only by the instance sampling job, never by dashboard reads.
func (r *Refresh) Cut(now time.Time) refreshmetrics.Sample {
	window := r.http.cut()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.readPool(now, true)
	s := r.sample
	s.Window = window
	s.At = now.UTC()
	r.sample = refreshmetrics.Sample{Limit: s.Limit, Active: s.Active, Peak: s.Active, Queued: s.Queued, QueuePeak: s.Queued}
	return s
}
