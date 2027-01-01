package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
	"github.com/redis/go-redis/v9"
)

// The same scoped snapshot store serves independent instances. Only raw
// five-second windows for the last hour and five-minute rollups are retained.
type RefreshStore struct {
	*SnapshotStore
	prefix          string
	local           string
	recent, history []refreshmetrics.Sample
	bucket          time.Time
}

func (s *SnapshotStore) ForRefresh(prefix, scope, instance string) *RefreshStore {
	return &RefreshStore{SnapshotStore: s, local: instance, prefix: strings.TrimSpace(prefix) + snapshotKeyPrefix + "refresh:{" + scope + "}:"}
}
func (s *RefreshStore) key(node string, short bool) string {
	if short {
		return s.prefix + "recent:" + node
	}
	return s.prefix + "history:" + node
}
func stamp(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }

func (s *RefreshStore) Save(ctx context.Context, p refreshmetrics.Sample) error {
	s.mu.Lock()
	s.recent = append(s.recent, p)
	for len(s.recent) > 0 && s.recent[0].At.Before(p.At.Add(-time.Hour)) {
		s.recent = s.recent[1:]
	}
	// A new process starts its own segment even within the same bucket.
	if s.bucket.IsZero() || !p.At.Truncate(5*time.Minute).Equal(s.bucket.Truncate(5*time.Minute)) {
		s.bucket = p.At
		s.history = append(s.history, refreshmetrics.Sample{})
	}
	last := len(s.history) - 1
	s.history[last].Add(p)
	rollup, keyTime := s.history[last], s.bucket
	for len(s.history) > 0 && s.history[0].At.Before(p.At.Add(-snapshotRetention)) {
		s.history = s.history[1:]
	}
	s.mu.Unlock()
	if s.client == nil {
		return nil
	}
	index := s.prefix + "instances"
	pipe := s.client.TxPipeline()
	pipe.ZAdd(ctx, index, redis.Z{Score: float64(p.At.UnixMilli()), Member: s.local})
	pipe.ZRemRangeByScore(ctx, index, "-inf", stamp(p.At.Add(-snapshotRetention)))
	pipe.Expire(ctx, index, snapshotRetention)
	for _, entry := range []struct {
		short  bool
		at     time.Time
		sample refreshmetrics.Sample
		ttl    time.Duration
	}{
		{true, p.At, p, time.Hour}, {false, keyTime, rollup, snapshotRetention},
	} {
		key := s.key(s.local, entry.short)
		data, err := json.Marshal(entry.sample)
		if err != nil {
			return err
		}
		score := stamp(entry.at)
		pipe.ZRemRangeByScore(ctx, key, score, score)
		pipe.ZAdd(ctx, key, redis.Z{Score: float64(entry.at.UnixMilli()), Member: data})
		pipe.ZRemRangeByScore(ctx, key, "-inf", stamp(p.At.Add(-entry.ttl)))
		pipe.Expire(ctx, key, entry.ttl)
	}
	_, err := pipe.Exec(ctx)
	return err
}

func decodeRefresh(raw []string) []refreshmetrics.Sample {
	items := make([]refreshmetrics.Sample, 0, len(raw))
	for _, data := range raw {
		var p refreshmetrics.Sample
		if json.Unmarshal([]byte(data), &p) == nil && !p.At.IsZero() {
			items = append(items, p)
		}
	}
	return items
}
func (s *RefreshStore) localPoints(short bool) []refreshmetrics.Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	if short {
		return append([]refreshmetrics.Sample(nil), s.recent...)
	}
	return append([]refreshmetrics.Sample(nil), s.history...)
}

// One index lookup and one pipeline regardless of the number of nodes.
func (s *RefreshStore) LatestRefresh(ctx context.Context, now time.Time) (map[string][]refreshmetrics.Sample, bool) {
	fallback := func() (map[string][]refreshmetrics.Sample, bool) {
		return map[string][]refreshmetrics.Sample{s.local: s.localPoints(true)}, false
	}
	if s.client == nil {
		return fallback()
	}
	rows, err := s.client.ZRevRangeByScoreWithScores(ctx, s.prefix+"instances", &redis.ZRangeBy{Max: "+inf", Min: stamp(now.Add(-7 * 24 * time.Hour)), Count: 128}).Result()
	if err != nil {
		return fallback()
	}
	cmds := make(map[string]*redis.StringSliceCmd)
	pipe := s.client.Pipeline()
	for _, row := range rows {
		id := fmt.Sprint(row.Member)
		if id == s.local {
			continue
		}
		last := time.UnixMilli(int64(row.Score))
		short := last.After(now.Add(-time.Hour))
		count := int64(12)
		if !short {
			count = 1
		}
		cmds[id] = pipe.ZRange(ctx, s.key(id, short), -count, -1)
	}
	if _, err = pipe.Exec(ctx); err != nil {
		return fallback()
	}
	out := map[string][]refreshmetrics.Sample{s.local: s.localPoints(true)}
	for id, cmd := range cmds {
		out[id] = decodeRefresh(cmd.Val())
	}
	return out, true
}

func (s *RefreshStore) History(ctx context.Context, id string, start, end time.Time, short bool) ([]refreshmetrics.Sample, error) {
	if s.client != nil {
		from := start
		if !short {
			from = start.Add(-5 * time.Minute)
		}
		raw, err := s.client.ZRangeByScore(ctx, s.key(id, short), &redis.ZRangeBy{Min: stamp(from), Max: stamp(end)}).Result()
		if err == nil && (len(raw) > 0 || id != s.local) {
			return decodeRefresh(raw), nil
		}
		if err != nil && id != s.local {
			return nil, err
		}
	}
	if id != s.local {
		return nil, nil
	}
	return s.localPoints(short), nil
}
