package job

import "context"

type AlertJob struct{ Evaluate func(context.Context) error }

// A Redis outage must not prevent the probe from running. SQL revision
// fencing, shared with the Outbox transaction, selects the writer.
func (AlertJob) PerInstance() bool               { return true }
func (AlertJob) Name() string                    { return "observability_refresh_alerts" }
func (AlertJob) Spec() string                    { return "@every 5s" }
func (j AlertJob) Run(ctx context.Context) error { return j.Evaluate(ctx) }
