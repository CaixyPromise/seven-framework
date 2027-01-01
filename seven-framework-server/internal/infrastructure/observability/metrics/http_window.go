package metrics

import (
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

// Use only matched route templates supplied by the HTTP middleware, never URLs.
type measurement struct {
	method, path string
	ms           float64
}
type httpWindow struct {
	mu                      sync.Mutex
	total, errors, measured int64
	ring                    []measurement
}

const latencyLimit = 4096

func (r *Refresh) recordHTTP(method, path string, status int, elapsed time.Duration) {
	if r == nil {
		return
	}
	w := &r.http
	w.mu.Lock()
	defer w.mu.Unlock()
	w.total++
	if status >= 500 && status < 600 {
		w.errors++
	}
	// Streaming lifetimes and protocol upgrades are not request latencies.
	if status == 101 || path == "" || path == "unmatched" || strings.HasSuffix(path, "/stream") {
		return
	}
	m := measurement{method, path, float64(elapsed) / float64(time.Millisecond)}
	if len(w.ring) < latencyLimit {
		w.ring = append(w.ring, m)
	} else {
		w.ring[w.measured%latencyLimit] = m
	}
	w.measured++
}
func (w *httpWindow) cut() *refreshmetrics.Window {
	w.mu.Lock()
	sample := &refreshmetrics.Window{HTTPCount: w.total, HTTP5xx: w.errors}
	points := w.ring
	w.ring = nil
	w.total, w.errors, w.measured = 0, 0, 0
	w.mu.Unlock()
	routes := make(map[string][]float64)
	for _, point := range points {

		key := point.method + " " + point.path
		routes[key] = append(routes[key], point.ms)
	}
	for route, values := range routes {
		slices.Sort(values)
		value := values[int(math.Ceil(float64(len(values))*.99))-1]
		if sample.Endpoint == "" || value > sample.P99Ms || value == sample.P99Ms && route < sample.Endpoint {
			sample.P99Ms = value
			sample.Endpoint = route
		}
	}
	return sample
}
