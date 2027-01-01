package tasks

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAttemptLeaseAndRetryWindow(t *testing.T) {
	ctx := context.WithValue(t.Context(), leaseKey{}, "current")
	if OwnsLease(t.Context(), "") || OwnsLease(ctx, "other") || !OwnsLease(ctx, "current") {
		t.Fatal("wrong lease accepted")
	}
	delay := time.Now().Add(4 * time.Minute)
	failure := RetryAt(errors.New("sensitive"), delay)
	status, code, n, at := outcome(failure, 2)
	if status != "FAILED" || code != "TASK_FAILED" || n != 3 || at == nil || !at.Equal(delay) {
		t.Fatal(status, code, n, at)
	}
	status, _, _, at = outcome(failure, 3)
	if status != "DEAD" || at != nil {
		t.Fatal("bypassed retry limit")
	}
	for _, deadline := range []time.Time{delay, time.Now().Add(-time.Second)} {
		status, code, n, at = outcome(DeferUntil(deadline), 2)
		if status != "PENDING" || code != "" || n != 2 || at == nil || at.Before(deadline) {
			t.Fatal("quota hold consumed retry")
		}
	}
}
