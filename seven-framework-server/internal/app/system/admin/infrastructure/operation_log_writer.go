package infrastructure

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/system/admin/domain"
)

const asyncOperationLogQueueSize = 256

// AsyncOperationLogWriter is only for best-effort records. One slow database
// must not turn a full queue into an unbounded number of blocked goroutines.
type AsyncOperationLogWriter struct {
	repository domain.OperationLogRepository
	queue      chan domain.OperationLog
	done       chan struct{}
	cancel     context.CancelFunc
	mu         sync.RWMutex
	closed     bool
	lost       atomic.Uint64
}

func NewAsyncOperationLogWriter(repository domain.OperationLogRepository) *AsyncOperationLogWriter {
	if repository == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	writer := &AsyncOperationLogWriter{
		repository: repository,
		queue:      make(chan domain.OperationLog, asyncOperationLogQueueSize),
		done:       make(chan struct{}),
		cancel:     cancel,
	}
	go writer.run(ctx)
	return writer
}

func (w *AsyncOperationLogWriter) Enqueue(_ context.Context, item domain.OperationLog) {
	if w == nil {
		return
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return
	}
	select {
	case w.queue <- item:
	default:
		w.recordLoss("queue_full")
	}
}

func (w *AsyncOperationLogWriter) recordLoss(reason string) {
	// Rate-limit diagnostics while the database is down. Never log SQL values.
	if n := w.lost.Add(1); n == 1 || n%100 == 0 {
		log.Printf("operation_log_skipped reason=%s total=%d", reason, n)
	}
}

func (w *AsyncOperationLogWriter) run(ctx context.Context) {
	defer close(w.done)
	for item := range w.queue {
		if ctx.Err() != nil {
			return
		}
		w.save(ctx, item)
	}
}

func (w *AsyncOperationLogWriter) save(parent context.Context, item domain.OperationLog) {
	defer func() {
		if recover() != nil {
			w.recordLoss("insert_panic")
		}
	}()
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	if _, err := w.repository.InsertOperationLog(ctx, &item); err != nil {
		w.recordLoss("insert_failed")
	}
}

func (w *AsyncOperationLogWriter) Shutdown(ctx context.Context) error {
	if w == nil {
		return nil
	}
	defer w.cancel()
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.queue)
	}
	w.mu.Unlock()
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		log.Printf("operation_log_drain_timeout remaining=%d", len(w.queue))
		return ctx.Err()
	}
}
