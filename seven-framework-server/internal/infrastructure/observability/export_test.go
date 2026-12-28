package observability

import (
	"context"
	"errors"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type probeExporter struct {
	sdktrace.SpanExporter
	err error
}

func (p *probeExporter) ExportSpans(context.Context, []sdktrace.ReadOnlySpan) error { return p.err }

func TestExportProbe(t *testing.T) {
	p := &probeExporter{err: errors.New("offline")}
	e := trackedExporter{SpanExporter: p, health: &exportHealth{}}
	if e.ExportSpans(t.Context(), nil) == nil || e.health.failed.Load() == 0 || e.health.ok.Load() != 0 {
		t.Fatal("missing failure")
	}
	p.err = nil
	if e.ExportSpans(t.Context(), nil) != nil || e.health.ok.Load() == 0 {
		t.Fatal("missing recovery")
	}
}
