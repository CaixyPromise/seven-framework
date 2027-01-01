package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	jobregistry "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/job/registry"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
	"go.uber.org/zap"
)

type testJob struct {
	name  string
	spec  string
	count *atomic.Int64
}

func (j testJob) Name() string { return j.name }
func (j testJob) Spec() string { return j.spec }
func (j testJob) Run(ctx context.Context) error {
	_ = ctx
	j.count.Add(1)
	return nil
}

func TestSchedulerRunsJob(t *testing.T) {
	reg := jobregistry.New()
	service, err := New(config.SchedulerConfig{
		Enabled:  true,
		Timezone: "Asia/Shanghai",
		Lock: config.SchedulerLockConfig{
			Enabled: false,
			TTL:     time.Second,
		},
	}, zap.NewNop(), reg, nil, nil)
	if err != nil {
		t.Fatalf("new scheduler: %v", err)
	}
	var counter atomic.Int64
	if err := service.Register(testJob{name: "demo", spec: "*/1 * * * * *", count: &counter}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := service.Start(context.Background()); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() { _ = service.Stop(context.Background()) }()
	time.Sleep(2200 * time.Millisecond)
	if counter.Load() == 0 {
		t.Fatal("expected scheduled job to run at least once")
	}
}

type boundedJob struct {
	testJob
	ttl time.Duration
}

func (j boundedJob) SchedulerLockTTL() time.Duration { return j.ttl }

func TestJobLockTTLCannotExtendConfiguredLock(t *testing.T) {
	for _, tc := range []struct {
		job  Job
		want time.Duration
	}{
		{testJob{}, time.Minute},
		{boundedJob{ttl: 0}, time.Minute},
		{boundedJob{ttl: 7 * time.Second}, 7 * time.Second},
		{boundedJob{ttl: 2 * time.Minute}, time.Minute},
	} {
		if got := jobLockTTL(tc.job, time.Minute); got != tc.want {
			t.Errorf("got %v, want %v", got, tc.want)
		}
	}
}

type perInstanceJob struct{ testJob }

func (perInstanceJob) PerInstance() bool { return true }

type countingLock struct{ attempts atomic.Int64 }

func (l *countingLock) TryLock(context.Context, string, time.Duration) (string, bool, error) {
	l.attempts.Add(1)
	return "", false, nil
}
func (l *countingLock) Unlock(context.Context, string, string) (bool, error) { return true, nil }
func (l *countingLock) Refresh(context.Context, string, string, time.Duration) (bool, error) {
	return true, nil
}

func TestOnlyInstanceJobsSkipSingletonLock(t *testing.T) {
	lock := &countingLock{}
	s, err := New(config.SchedulerConfig{Enabled: true, Timezone: "UTC", Lock: config.SchedulerLockConfig{Enabled: true, TTL: time.Second}}, zap.NewNop(), jobregistry.New(), lock, nil)
	if err != nil {
		t.Fatal(err)
	}
	var local, normal atomic.Int64
	if err = s.Register(perInstanceJob{testJob{name: "per-instance", spec: "@every 5s", count: &local}}); err != nil {
		t.Fatal(err)
	}
	if err = s.Register(testJob{name: "normal", spec: "@every 5s", count: &normal}); err != nil {
		t.Fatal(err)
	}
	for _, entry := range s.cron.Entries() {
		entry.Job.Run()
	}
	if normal.Load() != 0 || local.Load() != 1 || lock.attempts.Load() != 1 {
		t.Fatal("unexpected scheduler lock scope")
	}
}
