package observability

import (
	"context"
	"sync/atomic"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type exportHealth struct{ ok, failed atomic.Int64 }
type trackedExporter struct {
	sdktrace.SpanExporter
	health *exportHealth
}

func (e *trackedExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	err := e.SpanExporter.ExportSpans(ctx, spans)
	if err != nil {
		e.health.failed.Store(time.Now().UnixMilli())
	} else {
		e.health.ok.Store(time.Now().UnixMilli())
	}
	return err
}
