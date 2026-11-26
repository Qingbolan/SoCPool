package postgres

import (
	"context"
	"encoding/json"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/reporting"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

// Aggregate leaves large populations in PostgreSQL, using the dedicated reporting pool.
// The metadata, percentiles, interval union and contribution totals share one MVCC snapshot.
func (s *Store) Aggregate(ctx context.Context, tenant string, f reporting.Filter, field string) (reporting.Snapshot, map[string]any, error) {
	return s.aggregate(ctx, tenant, f, field, false, false)
}

// AggregatePool returns only aggregate values and is restricted to administrator use.
func (s *Store) AggregatePool(ctx context.Context, f reporting.Filter, field string) (reporting.Snapshot, map[string]any, error) {
	return s.aggregate(ctx, "", f, field, true, false)
}
func (s *Store) aggregate(ctx context.Context, tenant string, f reporting.Filter, field string, pool bool, detail bool) (reporting.Snapshot, map[string]any, error) {
	meta := reporting.Snapshot{ID: domain.NewID(), Filter: f, PolicyHash: s.Config.Hash}
	m := reporting.Measurements{Counts: map[string]int{"logical_calls": 0, "attempt_starts": 0, "uncertain_starts": 0, "succeeded": 0, "failed": 0, "partial": 0, "unknown": 0, "cancelled": 0, "expired": 0, "interrupted": 0, "pending": 0}}
	tx, e := s.Reports.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return meta, nil, e
	}
	defer tx.Rollback(ctx)
	if e = tx.QueryRow(ctx, "SELECT transaction_timestamp()").Scan(&meta.AsOf); e != nil {
		return meta, nil, e
	}
	predicate := `r.tenant_id=$1 AND ($2='' OR r.run_id::text=$2) AND ($3='' OR r.data->>'experiment_id'=$3) AND ($4='' OR r.model=$4) AND ($5='' OR r.data->>'method_id'=$5) AND ($6='' OR r.data->>'mode'=$6) AND ($7='' OR r.state=$7) AND r.created_at >= $8 AND r.created_at < $9`
	if pool {
		predicate = strings.Replace(predicate, "r.tenant_id=$1", "r.tenant_id<>'__system' AND $1=''", 1)
	}
	requestPredicate := predicate
	args := []any{tenant, f.RunID, f.ExperimentID, f.Model, f.Method, f.Mode, f.State, f.From, f.To}
	rows, e := tx.Query(ctx, "SELECT r.state,count(*) FROM requests r WHERE "+predicate+" GROUP BY r.state", args...)
	if e != nil {
		return meta, nil, e
	}
	for rows.Next() {
		var state domain.State
		var n int
		if e = rows.Scan(&state, &n); e != nil {
			rows.Close()
			return meta, nil, e
		}
		m.Counts["logical_calls"] += n
		if state.Terminal() {
			m.Counts[string(state)] = n
		} else {
			m.Counts["pending"] += n
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return meta, nil, e
	}
	latencyArgs := append(append([]any(nil), args...), field)
	e = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE data->'timing'->>$10 IS NOT NULL),count(*) FILTER(WHERE data->'timing'->>$10 IS NULL),percentile_cont(.5) WITHIN GROUP (ORDER BY (data->'timing'->>$10)::float8),percentile_cont(.95) WITHIN GROUP (ORDER BY (data->'timing'->>$10)::float8),percentile_cont(.99) WITHIN GROUP (ORDER BY (data->'timing'->>$10)::float8) FROM requests r WHERE `+predicate+` AND r.state='succeeded'`, latencyArgs...).Scan(&m.LatencyObserved, &m.LatencyMissing, &m.Quantiles[0], &m.Quantiles[1], &m.Quantiles[2])
	if e != nil {
		return meta, nil, e
	}
	// The tenant/request foreign key guarantees ownership. Only join requests
	// when the window or an explicit filter depends on request columns.
	attemptArgs := args
	source := " FROM attempts a JOIN requests r ON r.id=a.request_id AND r.tenant_id=a.tenant_id WHERE "
	attemptPredicate := requestPredicate
	if f.AttemptWindow && !pool && tenant != "" && f.RunID == "" && f.ExperimentID == "" && f.Method == "" && f.Model == "" && f.Mode == "" && f.State == "" {
		source = " FROM attempts a WHERE "
		attemptPredicate = "a.tenant_id=$1 AND r.created_at >= $2 AND r.created_at < $3"
		attemptArgs = []any{tenant, f.From, f.To}
	}
	attemptSource := func(clock string) string {
		return source + strings.ReplaceAll(attemptPredicate, "r.created_at", clock)
	}
	relation := attemptSource("r.created_at")
	if f.AttemptWindow {
		relation = attemptSource("COALESCE(a.start_at,a.intent_at)")
	}
	var starts, uncertain int
	e = tx.QueryRow(ctx, `SELECT count(*),count(a.start_at),count(*) FILTER(WHERE a.start_at IS NULL),count(*) FILTER(WHERE a.duration_us IS NULL),COALESCE(sum(a.duration_us)::float8/1000,0),sum((a.data->'usage'->>'input_tokens')::bigint)::bigint,sum((a.data->'usage'->>'output_tokens')::bigint)::bigint,count(a.data->'usage'->>'input_tokens'),count(a.data->'usage'->>'output_tokens'),count(*) FILTER(WHERE a.start_at IS NULL OR a.end_at IS NULL OR a.end_at<a.start_at OR a.data->>'measurement_quality'<>'complete'),count(DISTINCT a.data->>'process_epoch') FILTER(WHERE a.start_at IS NOT NULL AND a.end_at>=a.start_at AND a.data->>'measurement_quality'='complete')`+relation, attemptArgs...).Scan(&m.Attempts, &starts, &uncertain, &m.DurationMissing, &m.TotalMS, &m.InputTokens, &m.OutputTokens, &m.InputObserved, &m.OutputObserved, &m.IntervalMissing, &m.ClockDomains)
	if e != nil {
		return meta, nil, e
	}
	m.Counts["attempt_starts"] = starts
	m.Counts["uncertain_starts"] = uncertain
	e = tx.QueryRow(ctx, `WITH intervals AS (SELECT a.id,a.start_at,a.end_at`+relation+` AND a.start_at IS NOT NULL AND a.end_at>=a.start_at AND a.data->>'measurement_quality'='complete'), ordered AS (SELECT *,max(end_at) OVER(ORDER BY start_at,id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING) AS previous_end FROM intervals), grouped AS (SELECT *,sum(CASE WHEN previous_end IS NULL OR start_at>previous_end THEN 1 ELSE 0 END) OVER(ORDER BY start_at,id) AS island FROM ordered), unions AS (SELECT min(start_at) AS left_at,max(end_at) AS right_at FROM grouped GROUP BY island) SELECT COALESCE(sum(extract(epoch FROM right_at-left_at))*1000,0)::float8 FROM unions`, attemptArgs...).Scan(&m.ActiveMS)
	if e != nil {
		return meta, nil, e
	}
	meta.Contribution, e = contribution(ctx, tx, tenant, f.From, f.To)
	if e != nil {
		return meta, nil, e
	}
	if e = tx.QueryRow(ctx, "SELECT count(*) FROM requests WHERE ($1='' OR tenant_id=$1) AND tenant_id<>'__system' AND finished_at >= $2 AND finished_at < $3", tenant, f.From, f.To).Scan(&meta.CompletedInWindow); e != nil {
		return meta, nil, e
	}
	if f.RunID != "" {
		var b []byte
		var run domain.Run
		if e = tx.QueryRow(ctx, "SELECT data FROM runs WHERE tenant_id=$1 AND id::text=$2", tenant, f.RunID).Scan(&b); e != nil {
			return meta, nil, e
		}
		if e = json.Unmarshal(b, &run); e != nil {
			return meta, nil, e
		}
		meta.Runs = []domain.Run{run}
		meta.PolicyHash = run.PolicyHash
	}
	if detail {
		meta.Requests = make([]domain.Request, 0, 8)
		meta.Buckets = map[string]reporting.ActivityBucket{}
		rows, e := tx.Query(ctx, "SELECT r.data FROM requests r WHERE "+requestPredicate+" ORDER BY r.created_at DESC,r.id DESC LIMIT 8", args...)
		if e != nil {
			return meta, nil, e
		}
		for rows.Next() {
			var b []byte
			var request domain.Request
			if e = rows.Scan(&b); e != nil {
				rows.Close()
				return meta, nil, e
			}
			if e = json.Unmarshal(b, &request); e != nil {
				rows.Close()
				return meta, nil, e
			}
			meta.Requests = append(meta.Requests, request)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return meta, nil, e
		}
		rows, e = tx.Query(ctx, `SELECT at,sum(starts)::int,sum(completed)::int FROM (
 SELECT date_trunc('minute',a.start_at) AS at,count(*) AS starts,0 AS completed`+attemptSource("a.start_at")+` GROUP BY 1
 UNION ALL
 SELECT date_trunc('minute',a.end_at) AS at,0 AS starts,count(*) AS completed`+attemptSource("a.end_at")+` AND a.data->>'state'='succeeded' GROUP BY 1
 ) events GROUP BY at ORDER BY at`, attemptArgs...)
		if e != nil {
			return meta, nil, e
		}
		for rows.Next() {
			var bucket reporting.ActivityBucket
			if e = rows.Scan(&bucket.At, &bucket.Starts, &bucket.Completed); e != nil {
				rows.Close()
				return meta, nil, e
			}
			meta.Buckets[bucket.At.UTC().Format(time.RFC3339)] = bucket
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return meta, nil, e
		}
	}
	if e = tx.Commit(ctx); e != nil {
		return meta, nil, e
	}
	return meta, m.Result(meta, field), nil
}

// Dashboard returns aggregate measurements, minute events and a bounded recent
// ledger in the same snapshot; it never loads an entire week of raw requests.
func (s *Store) Dashboard(ctx context.Context, tenant string, f reporting.Filter) (reporting.Snapshot, map[string]any, error) {
	f.AttemptWindow = true
	return s.aggregate(ctx, tenant, f, "upstream_latency_ms", false, true)
}
