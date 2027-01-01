package infrastructure

import (
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/refreshmetrics"
)

func TestRefreshLocalRollups(t *testing.T) {
	store := NewSnapshotStore(nil).ForRefresh("test", "local", "first")
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 800; i++ {
		err := store.Save(t.Context(), refreshmetrics.Sample{At: now.Add(time.Duration(i) * 5 * time.Second), Requests: 1, Peak: i % 12})
		if err != nil {
			t.Fatal(err)
		}
	}
	latest, shared := store.LatestRefresh(t.Context(), now)
	if shared || len(latest["first"]) != 721 {
		t.Fatal("local live retention")
	}
	items, err := store.History(t.Context(), "first", now, now.Add(2*time.Hour), false)
	if err != nil || len(items) != 14 || items[0].Peak != 11 || items[0].Requests != 60 || items[13].Requests != 20 {
		t.Fatalf("rollup %v %d", err, len(items))
	}
	other, err := store.History(t.Context(), "second", now, now.Add(time.Hour), false)
	if err != nil || len(other) > 0 {
		t.Fatal("cross-instance read")
	}
}
