package metrics

import (
	"sync"
	"testing"
	"time"
)

func TestRefreshWindowsAndPrometheus(t *testing.T) {
	recorder := NewRecorder(nil, nil)
	r := recorder.Refresh
	r.SetLimit(12)
	r.Queue()
	r.Admit(true, 12*time.Millisecond, true)
	r.Queue()
	r.Admit(true, 3*time.Second, false)
	r.Result(false)
	r.Result(true)
	p := r.Cut(time.Now())
	if p.Limit != 12 || p.Active != 1 || p.Queued != 0 || p.QueuePeak != 1 || p.WaitCount != 2 || p.Rejected != 1 || p.WaitMs != 3012 || p.Failed != 1 || p.Requests != 2 {
		t.Fatalf("bad counters %+v", p)
	}
	r.Release()
	p = r.Cut(time.Now())
	if p.Active != 0 || p.Peak != 1 || p.WaitCount != 0 || p.Requests != 0 {
		t.Fatalf("leaked counters %+v", p)
	}
	families, err := recorder.Registry().Gather()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range families {
		names[f.GetName()] = true
	}
	for _, name := range []string{"authorization_admission_limit", "authorization_admission_wait_seconds", "authorization_admission_rejections_total", "authorization_refresh_requests_total"} {
		if !names[name] {
			t.Fatal(name)
		}
	}
}
func TestRefreshConcurrentCuts(t *testing.T) {
	r := NewRecorder(nil, nil).Refresh
	var g sync.WaitGroup
	var total int64
	for range 60 {
		g.Go(func() {
			for range 30 {
				r.Admit(false, 0, true)
				r.Result(true)
				r.Release()
			}
		})
		total += r.Cut(time.Now()).Requests
	}
	g.Wait()
	p := r.Cut(time.Now())
	if total+p.Requests != 1800 || p.Active != 0 {
		t.Fatal("lost sample or permit")
	}
}

func TestHTTPWindowsSeparateEndpointsAndReset(t *testing.T) {
	r := NewRecorder(nil, nil)
	for i := 0; i < 500; i++ {
		r.RecordHTTPRequest("GET", "/fast", 200, time.Millisecond)
	}
	r.RecordHTTPRequest("POST", "/slow/:id", 503, 400*time.Millisecond)
	r.RecordHTTPRequest("GET", "unmatched", 404, 2*time.Second)
	r.RecordHTTPRequest("GET", "/notification/inbox/stream", 200, time.Minute)
	r.RecordHTTPRequest("GET", "/socket", 101, time.Hour)
	w := r.Refresh.Cut(time.Now()).Window
	if w.HTTPCount != 504 || w.HTTP5xx != 1 || w.P99Ms != 400 || w.Endpoint != "POST /slow/:id" {
		t.Fatal(w)
	}
	if w = r.Refresh.Cut(time.Now()).Window; w.HTTPCount != 0 || w.Endpoint != "" {
		t.Fatal(w)
	}
}
