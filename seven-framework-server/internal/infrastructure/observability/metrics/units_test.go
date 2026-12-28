package metrics

import (
	"testing"
	"time"
)

func TestDurationUnits(t *testing.T) {
	r := NewRecorder(nil, nil)
	r.RecordHTTPRequest("GET", "/users/:id", 200, 250*time.Millisecond)
	r.RecordSchedulerRun("mail", 250*time.Millisecond, nil)
	want := map[string]float64{"http_server_request_duration_seconds": .25, "scheduler_job_duration_seconds": .25, "http_server_request_duration_ms": 250, "scheduler_job_duration_ms": 250}
	families, err := r.Registry().Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range families {
		if v, ok := want[f.GetName()]; ok {
			if f.Metric[0].GetHistogram().GetSampleSum() != v {
				t.Error(f.GetName())
			}
			delete(want, f.GetName())
		}
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
}
