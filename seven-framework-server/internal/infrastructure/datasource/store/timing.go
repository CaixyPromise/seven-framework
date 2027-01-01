package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"github.com/ngrok/sqlmw"
	"sync/atomic"
	"time"
)

// StatementTimer observes driver execution only, excluding pool waits and
// application row processing. Never retain SQL, parameters or query results.
type StatementTimer struct {
	sqlmw.NullInterceptor
	peak atomic.Int64
}

func (t *StatementTimer) Open(d driver.Driver, dsn string) (*sql.DB, error) {
	connector, err := sqlmw.Driver(d, t).(driver.DriverContext).OpenConnector(dsn)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(connector), nil
}
func (t *StatementTimer) observe(start time.Time) {
	elapsed := time.Since(start).Nanoseconds()
	for old := t.peak.Load(); elapsed > old; old = t.peak.Load() {
		if t.peak.CompareAndSwap(old, elapsed) {
			break
		}
	}
}
func (t *StatementTimer) CutSQLPeak() time.Duration { return time.Duration(t.peak.Swap(0)) }
func (t *StatementTimer) ConnQueryContext(ctx context.Context, c driver.QueryerContext, q string, args []driver.NamedValue) (context.Context, driver.Rows, error) {
	defer t.observe(time.Now())
	return t.NullInterceptor.ConnQueryContext(ctx, c, q, args)
}
func (t *StatementTimer) ConnExecContext(ctx context.Context, c driver.ExecerContext, q string, args []driver.NamedValue) (driver.Result, error) {
	defer t.observe(time.Now())
	return t.NullInterceptor.ConnExecContext(ctx, c, q, args)
}
func (t *StatementTimer) StmtQueryContext(ctx context.Context, c driver.StmtQueryContext, q string, args []driver.NamedValue) (context.Context, driver.Rows, error) {
	defer t.observe(time.Now())
	return t.NullInterceptor.StmtQueryContext(ctx, c, q, args)
}
func (t *StatementTimer) StmtExecContext(ctx context.Context, c driver.StmtExecContext, q string, args []driver.NamedValue) (driver.Result, error) {
	defer t.observe(time.Now())
	return t.NullInterceptor.StmtExecContext(ctx, c, q, args)
}
