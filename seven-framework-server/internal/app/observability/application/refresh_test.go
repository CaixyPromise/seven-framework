package application

import (
	"context"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
)

type refreshStoreStub map[string][]refreshmetrics.Sample

func (s refreshStoreStub) LatestRefresh(context.Context, time.Time) (map[string][]refreshmetrics.Sample, bool) {
	return s, true
}
func (s refreshStoreStub) History(_ context.Context, id string, _, _ time.Time, _ bool) ([]refreshmetrics.Sample, error) {
	return s[id], nil
}
func TestRefreshUsesWindowTotalsAndDistinguishesStale(t *testing.T) {
	now := time.Now()
	s := &Service{}
	s.BindRefresh(refreshStoreStub{
		"b": {{At: now.Add(-70 * time.Second), Requests: 100}, {At: now.Add(-5 * time.Second), Requests: 8, Peak: 9, Active: 6, WaitCount: 2, WaitMs: 200}, {At: now, Requests: 2, Failed: 1, Peak: 3, Active: 2, WaitCount: 1, WaitMs: 100}},
		"a": {{At: now.Add(-40 * time.Second)}},
	})
	view, err := s.RefreshMetrics(t.Context(), "b", "1h")
	if err != nil || len(view.Instances) != 2 || !view.Instances[1].Stale || view.Instances[0].ID != "b" || view.Interval != 30 {
		t.Fatalf("view %v %v", view, err)
	}
	r := view.Instances[0].Sample
	if r.Requests != 10 || r.Failed != 1 || r.Peak != 9 || r.Active != 2 || r.WaitMs != 300 || r.WaitCount != 3 {
		t.Fatalf("unexpected window %+v", r)
	}
	if _, err = s.RefreshMetrics(t.Context(), "alien", "1h"); err == nil {
		t.Fatal("arbitrary instance accepted")
	}
	for span, width := range map[string]int{"6h": 300, "24h": 600, "7d": 3600} {
		history, err := s.RefreshMetrics(t.Context(), "b", span)
		if err != nil || history.Interval != width {
			t.Fatalf("range %s", span)
		}
		var total int64
		for _, p := range history.Trend {
			total += p.Requests
		}
		if total != 110 {
			t.Fatalf("%s lost samples", span)
		}
	}
}
