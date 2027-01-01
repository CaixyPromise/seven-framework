package job

import "context"

// Instance telemetry cannot use a cluster-wide singleton lock.
type RefreshJob struct{ Collect func(context.Context) error }

func (RefreshJob) Name() string                    { return "observability_authorization_refresh" }
func (RefreshJob) Spec() string                    { return "@every 5s" }
func (RefreshJob) PerInstance() bool               { return true }
func (j RefreshJob) Run(ctx context.Context) error { return j.Collect(ctx) }
