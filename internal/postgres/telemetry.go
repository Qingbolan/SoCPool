package postgres

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"strings"
	"sync/atomic"
	"time"
)

// WriteTelemetry records bounded, process-local database statement observations.
// It never retains SQL text, arguments, tenant identifiers or request bodies.
type WriteTelemetry struct {
	count       atomic.Int64
	nanoseconds atomic.Int64
	failed      atomic.Int64
}
type writeObservation struct{ at time.Time }
type writeObservationKey struct{}

func (t *WriteTelemetry) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	sql := strings.ToUpper(strings.TrimSpace(data.SQL))
	for _, verb := range []string{"INSERT ", "UPDATE ", "DELETE ", "COMMIT"} {
		if strings.HasPrefix(sql, verb) {
			return context.WithValue(ctx, writeObservationKey{}, writeObservation{time.Now()})
		}
	}
	return ctx
}
func (t *WriteTelemetry) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if observation, ok := ctx.Value(writeObservationKey{}).(writeObservation); ok {
		t.observe(observation.at, data.Err)
	}
}
func (t *WriteTelemetry) TraceCopyFromStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceCopyFromStartData) context.Context {
	return context.WithValue(ctx, writeObservationKey{}, writeObservation{time.Now()})
}
func (t *WriteTelemetry) TraceCopyFromEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceCopyFromEndData) {
	if observation, ok := ctx.Value(writeObservationKey{}).(writeObservation); ok {
		t.observe(observation.at, data.Err)
	}
}
func (t *WriteTelemetry) observe(at time.Time, err error) {
	t.nanoseconds.Add(time.Since(at).Nanoseconds())
	t.count.Add(1)
	if err != nil {
		t.failed.Add(1)
	}
}
func (t *WriteTelemetry) Prometheus(w io.Writer) {
	fmt.Fprintf(w, "# TYPE socpool_database_write_seconds summary\nsocpool_database_write_seconds_sum %.9f\nsocpool_database_write_seconds_count %d\nsocpool_database_write_errors_total %d\n", float64(t.nanoseconds.Load())/1e9, t.count.Load(), t.failed.Load())
}

// Monitoring uses only bounded labels. Retained ledger populations are gauges,
// because the configured retention policy can remove old observations.
func (s *Store) Monitoring(ctx context.Context) (string, error) {
	var b strings.Builder
	rows, e := s.Reports.Query(ctx, "SELECT state,count(*) FROM requests GROUP BY state")
	if e != nil {
		return "", e
	}
	for rows.Next() {
		var state string
		var n int64
		if e = rows.Scan(&state, &n); e != nil {
			rows.Close()
			return "", e
		}
		fmt.Fprintf(&b, "socpool_requests{status_class=%q} %d\n", state, n)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return "", e
	}
	rows, e = s.Reports.Query(ctx, `SELECT COALESCE(data->>'state','unknown'),count(*),count(*) FILTER(WHERE data->'usage'->>'input_tokens' IS NULL),count(*) FILTER(WHERE duration_us IS NULL),count(*) FILTER(WHERE data->>'upstream_status'='429') FROM attempts GROUP BY data->>'state'`)
	if e != nil {
		return "", e
	}
	for rows.Next() {
		var state string
		var n, usage, duration, limited int64
		if e = rows.Scan(&state, &n, &usage, &duration, &limited); e != nil {
			rows.Close()
			return "", e
		}
		fmt.Fprintf(&b, "socpool_attempts{status_class=%q} %d\nsocpool_attempt_usage_missing{status_class=%q} %d\nsocpool_attempt_duration_missing{status_class=%q} %d\nsocpool_upstream_429{status_class=%q} %d\n", state, n, state, usage, state, duration, state, limited)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return "", e
	}
	var age, outbox float64
	e = s.Reports.QueryRow(ctx, `SELECT COALESCE((SELECT GREATEST(0,extract(epoch FROM now()-min(created_at)))::float8 FROM requests WHERE state IN ('queued','retry_wait')),0),COALESCE((SELECT GREATEST(0,extract(epoch FROM now()-min(updated_at)))::float8 FROM mail_outbox WHERE state IN ('pending','delivery_unknown','needs_attention')),0)`).Scan(&age, &outbox)
	if e != nil {
		return "", e
	}
	fmt.Fprintf(&b, "socpool_queue_oldest_seconds %g\nsocpool_outbox_oldest_seconds %g\n", age, outbox)
	for name, pool := range map[string]*pgxpool.Pool{"execution": s.Pool, "reporting": s.Reports} {
		v := pool.Stat()
		fmt.Fprintf(&b, "socpool_database_connections{pool=%q} %d\nsocpool_database_acquired_connections{pool=%q} %d\nsocpool_database_acquire_seconds_total{pool=%q} %g\n", name, v.TotalConns(), name, v.AcquiredConns(), name, v.AcquireDuration().Seconds())
	}
	s.Writes.Prometheus(&b)
	return b.String(), nil
}
