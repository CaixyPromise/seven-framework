// Package executor runs finite batches without starting a goroutine per item.
package executor

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/xcontext"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// Batch reserves independent capacity for urgent work. Each item owns its result slot.
func Batch[T any](ctx context.Context, items []T, workers int, fn func(context.Context, T) error) error {
	if len(items) == 0 {
		return nil
	}
	workers = max(1, min(workers, len(items)))
	results := make([]error, len(items))
	var group sync.WaitGroup
	for offset := range workers {
		group.Go(func() {
			for j := offset; j < len(items); j += workers {
				if ctx.Err() != nil {
					results[j] = ctx.Err()
					return
				}
				results[j] = run(ctx, items[j], fn)
			}
		})
	}
	group.Wait()
	return errors.Join(results...)
}

func run[T any](ctx context.Context, item T, fn func(context.Context, T) error) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("background task interrupted")
		}
	}()
	return fn(ctx, item)
}

// Start links retries to their source without inheriting an expired request deadline.
func Start(ctx context.Context, name, parent string, attempt int, ready int64) (context.Context, func(error)) {
	source := propagation.TraceContext{}.Extract(ctx, propagation.MapCarrier{"traceparent": parent})
	opts := []trace.SpanStartOption{trace.WithSpanKind(trace.SpanKindConsumer)}
	if attempt > 0 {
		if sc := trace.SpanContextFromContext(source); sc.IsValid() {
			opts = append(opts, trace.WithLinks(trace.Link{SpanContext: sc}), trace.WithNewRoot())
		}
	}
	ctx, span := otel.Tracer("seven.job").Start(source, name, opts...)
	if sc := span.SpanContext(); sc.IsValid() {
		ctx = xcontext.WithTraceID(ctx, sc.TraceID().String())
	}
	span.SetAttributes(attribute.Int("task.attempt", attempt+1))
	if ready > 0 {
		span.SetAttributes(attribute.Int64("task.wait_ms", max(0, time.Now().UnixMilli()-ready)))
	}
	return ctx, func(err error) {
		if err != nil {
			span.SetStatus(codes.Error, "")
		}
		span.End()
	}
}
