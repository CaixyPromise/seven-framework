package executor

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBatchRecoversAndContinues(t *testing.T) {
	var done atomic.Int32
	err := Batch(t.Context(), []int{1, 2, 3, 4}, 2, func(_ context.Context, id int) error {
		done.Add(1)
		if id == 1 {
			panic("private")
		}
		return nil
	})
	if err == nil || strings.Contains(err.Error(), "private") || done.Load() != 4 {
		t.Fatalf("done=%d err=%v", done.Load(), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(Batch(ctx, []int{1}, 0, func(context.Context, int) error { t.Error("ran cancelled task"); return nil }), context.Canceled) {
		t.Fatal("missing cancellation")
	}
}
