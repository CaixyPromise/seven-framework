package application

import (
	"context"
	"sort"
	"time"

	obsfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/observability/facade"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
)

type RefreshSamples interface {
	LatestRefresh(context.Context, time.Time) (map[string][]refreshmetrics.Sample, bool)
	History(context.Context, string, time.Time, time.Time, bool) ([]refreshmetrics.Sample, error)
}

func (s *Service) BindRefresh(store RefreshSamples) { s.refresh = store }

func (s *Service) RefreshMetrics(ctx context.Context, id, span string) (*obsfacade.RefreshVO, error) {
	query := buildQuery("", span)
	now := query.EndTime
	result := &obsfacade.RefreshVO{GeneratedAt: now, Instances: []obsfacade.RefreshInstance{}, Trend: []refreshmetrics.Sample{}}
	if s.refresh == nil {
		return result, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	items, shared := s.refresh.LatestRefresh(ctx, now)
	result.Shared = shared
	for name, points := range items {
		if len(points) == 0 {
			continue
		}
		last := points[len(points)-1]
		point := refreshmetrics.Sample{}
		for _, p := range points {
			if p.At.After(last.At.Add(-time.Minute)) {
				point.Add(p)
			}
		}
		result.Instances = append(result.Instances, obsfacade.RefreshInstance{ID: name, Stale: now.Sub(last.At) > 20*time.Second, Sample: point})
	}
	sort.Slice(result.Instances, func(i, j int) bool {
		a, b := result.Instances[i], result.Instances[j]
		if a.Stale != b.Stale {
			return !a.Stale
		}
		return a.ID < b.ID
	})
	if id == "" {
		return result, nil
	}
	if _, known := items[id]; !known {
		return nil, apperrors.Params("该实例没有可用的采样记录")
	}
	raw, err := s.refresh.History(ctx, id, query.StartTime, now, query.RangeKey == "1h")
	if err != nil {
		return nil, apperrors.ServiceUnavailable("暂时无法读取该实例的历史指标")
	}
	width := map[string]time.Duration{"1h": 30 * time.Second, "6h": 5 * time.Minute, "24h": 10 * time.Minute, "7d": time.Hour}[query.RangeKey]
	result.Interval = int(width.Seconds())
	result.Trend = groupRefresh(raw, query.StartTime, now, width)
	return result, nil
}

func groupRefresh(raw []refreshmetrics.Sample, start, end time.Time, width time.Duration) []refreshmetrics.Sample {
	out := []refreshmetrics.Sample{}
	var bucket time.Time
	for _, p := range raw {
		if p.At.Before(start) || p.At.After(end) {
			continue
		}
		if !p.At.Truncate(width).Equal(bucket) {
			bucket = p.At.Truncate(width)
			out = append(out, refreshmetrics.Sample{})
		}
		out[len(out)-1].Add(p)
	}
	return out
}
