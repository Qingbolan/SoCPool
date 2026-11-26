package postgres

import (
	"context"
	"encoding/json"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"time"
)

type Input struct {
	Request domain.Request
	Body    []byte
}

func (s *Store) capacity(ctx context.Context, tx pgx.Tx, tenant string, n int, bytes int64) error {
	var total, own int
	e := tx.QueryRow(ctx, "SELECT (SELECT outstanding FROM capacity_counters WHERE scope='global'),COALESCE((SELECT outstanding FROM capacity_counters WHERE scope='tenant:'||$1),0)", tenant).Scan(&total, &own)
	if e != nil {
		return e
	}
	if total+n > s.Config.Scheduler.MaxQueuedGlobal || own+n > s.Config.Scheduler.MaxQueuedPerTenant {
		return domain.ErrCapacity
	}
	var used int64
	if e = tx.QueryRow(ctx, "SELECT bytes FROM storage_counter WHERE id").Scan(&used); e != nil {
		return e
	}
	if used+bytes > s.Config.Limits.StorageBytes {
		return domain.ErrCapacity
	}
	return nil
}

var requestColumns = []string{"id", "tenant_id", "run_id", "batch_id", "endpoint", "model", "kind", "state", "version", "lease_epoch", "ready_at", "deadline", "created_at", "idem_digest", "body_digest", "data"}

func requestValues(r domain.Request) []any {
	b, _ := json.Marshal(r)
	return []any{r.ID, r.TenantID, nullable(r.RunID), nullable(r.BatchID), r.Endpoint, r.Model, r.Kind, string(r.State), r.Version, r.LeaseEpoch, r.ReadyAt, r.Deadline, r.AcceptedAt, nullable(r.IdemDigest), r.BodyDigest, b}
}
func insert(ctx context.Context, tx pgx.Tx, r domain.Request) error {
	_, e := tx.Exec(ctx, `INSERT INTO requests(id,tenant_id,run_id,batch_id,endpoint,model,kind,state,version,lease_epoch,ready_at,deadline,created_at,idem_digest,body_digest,data) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`, requestValues(r)...)
	if e != nil {
		return e
	}
	return event(ctx, tx, r)
}
func (s *Store) Accept(ctx context.Context, r domain.Request) (domain.Request, bool, error) {
	tx, e := s.beginCapacityTransaction(ctx, s.Pool)
	if e != nil {
		return r, false, e
	}
	defer tx.Rollback(ctx)
	// Serialize admission before looking up idempotency so concurrent duplicate submissions see the winner.
	if r.IdemDigest != "" {
		var b []byte
		var digest string
		e = tx.QueryRow(ctx, "SELECT data,body_digest FROM requests WHERE tenant_id=$1 AND endpoint=$2 AND idem_digest=$3", r.TenantID, r.Endpoint, r.IdemDigest).Scan(&b, &digest)
		if e == nil {
			var old domain.Request
			if e = json.Unmarshal(b, &old); e != nil {
				return r, false, e
			}
			if digest != r.BodyDigest {
				return old, true, domain.ErrConflict
			}
			return old, true, nil
		}
		if e != pgx.ErrNoRows {
			return r, false, e
		}
	}
	if e = s.capacity(ctx, tx, r.TenantID, 1, 0); e != nil {
		return r, false, e
	}
	if e = insert(ctx, tx, r); e != nil {
		return r, false, e
	}
	return r, false, tx.Commit(ctx)
}
func (s *Store) AcceptBatch(ctx context.Context, b domain.Batch, idem, digest string, inputs []Input) (string, bool, error) {
	tx, e := s.beginCapacityTransaction(ctx, s.Pool)
	if e != nil {
		return "", false, e
	}
	defer tx.Rollback(ctx)
	var id, oldDigest string
	e = tx.QueryRow(ctx, "SELECT id::text,body_digest FROM batches WHERE tenant_id=$1 AND idem_digest=$2", b.TenantID, idem).Scan(&id, &oldDigest)
	if e == nil {
		if digest != oldDigest {
			return id, true, domain.ErrConflict
		}
		return id, true, nil
	}
	if e != pgx.ErrNoRows {
		return "", false, e
	}
	var size int64
	for _, in := range inputs {
		size += int64(len(in.Body) + 64)
	}
	if e = s.capacity(ctx, tx, b.TenantID, len(inputs), size); e != nil {
		return "", false, e
	}
	if _, e = tx.Exec(ctx, "INSERT INTO batches(id,tenant_id,idem_digest,body_digest,total,expires_at) VALUES($1,$2,$3,$4,$5,$6)", b.ID, b.TenantID, idem, digest, len(inputs), b.ExpiresAt); e != nil {
		return "", false, e
	}

	requests := make([][]any, 0, len(inputs))
	payloads := make([][]any, 0, len(inputs))
	items := make([][]any, 0, len(inputs))
	for i, in := range inputs {
		cipher, e := s.Vault.Encrypt(b.TenantID, in.Body)
		if e != nil {
			return "", false, e
		}
		requests = append(requests, requestValues(in.Request))
		payloads = append(payloads, []any{in.Request.ID, b.TenantID, cipher, b.ExpiresAt})
		items = append(items, []any{b.ID, b.TenantID, i, in.Request.CustomID, in.Request.ID})
	}
	for _, table := range []struct {
		name    string
		columns []string
		rows    [][]any
	}{{"requests", requestColumns, requests}, {"payloads", []string{"request_id", "tenant_id", "ciphertext", "expires_at"}, payloads}, {"batch_items", []string{"batch_id", "tenant_id", "ordinal", "custom_id", "request_id"}, items}} {
		if _, e = tx.CopyFrom(ctx, pgx.Identifier{table.name}, table.columns, pgx.CopyFromRows(table.rows)); e != nil {
			return "", false, e
		}
	}
	if len(inputs) > 0 {
		if e = event(ctx, tx, inputs[0].Request); e != nil {
			return "", false, e
		}
	}

	return b.ID, false, tx.Commit(ctx)
}
func (s *Store) Batch(ctx context.Context, tenant, id string) (domain.Batch, error) {
	b := domain.Batch{Counts: map[string]int{}}
	var cancelled bool
	e := s.Pool.QueryRow(ctx, "SELECT id::text,tenant_id,total,created_at,expires_at,cancel_requested FROM batches WHERE tenant_id=$1 AND id::text=$2", tenant, id).Scan(&b.ID, &b.TenantID, &b.Total, &b.CreatedAt, &b.ExpiresAt, &cancelled)
	if e != nil {
		return b, notFound(e)
	}
	rows, e := s.Pool.Query(ctx, "SELECT state,count(*) FROM requests WHERE tenant_id=$1 AND batch_id::text=$2 GROUP BY state", tenant, id)
	if e != nil {
		return b, e
	}
	defer rows.Close()
	pending := 0
	for rows.Next() {
		var state domain.State
		var n int
		if e = rows.Scan(&state, &n); e != nil {
			return b, e
		}
		b.Counts[string(state)] = n
		if !state.Terminal() {
			pending += n
		}
	}
	b.State = "running"
	if cancelled {
		b.State = "cancelling"
	}
	if pending == 0 {
		b.State = "completed"
		if b.Counts["succeeded"] != b.Total {
			b.State = "completed_with_errors"
		}
		if cancelled {
			b.State = "cancelled"
		}
	}
	return b, rows.Err()
}
func (s *Store) Pending(ctx context.Context) ([]domain.Request, error) {
	return s.RequestList(ctx, "", `state IN ('queued','retry_wait')`, nil, 50000)
}

// RequestList is internal: predicates are constant server-owned SQL, never user input.
func (s *Store) RequestList(ctx context.Context, tenant, predicate string, args []any, limit int) ([]domain.Request, error) {
	a := []any{tenant, limit}
	a = append(a, args...)
	rows, e := s.Pool.Query(ctx, "SELECT data FROM requests WHERE ($1='' OR tenant_id=$1) AND "+predicate+" ORDER BY created_at,id LIMIT $2", a...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Request{}
	for rows.Next() {
		var b []byte
		var r domain.Request
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &r); e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (s *Store) Cleanup(ctx context.Context) error {
	tx, e := s.beginCapacityTransaction(ctx, s.Reports)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	_, e = tx.Exec(ctx, `
 DELETE FROM payloads WHERE request_id IN (SELECT request_id FROM payloads WHERE expires_at<now() ORDER BY expires_at LIMIT 5000);
 DELETE FROM results WHERE request_id IN (SELECT request_id FROM results WHERE expires_at<now() ORDER BY expires_at LIMIT 5000);
 UPDATE exports SET content=NULL,state='expired' WHERE id IN (SELECT id FROM exports WHERE expires_at<now() AND state<>'expired' ORDER BY expires_at LIMIT 5000);
 UPDATE reservations SET released=true WHERE (attempt_id,domain_id) IN (SELECT attempt_id,domain_id FROM reservations WHERE NOT released AND hold_until<=now() ORDER BY hold_until LIMIT 5000);
 DELETE FROM events WHERE seq IN (SELECT seq FROM events WHERE created_at<now()-interval '1 day' ORDER BY created_at LIMIT 10000);
 DELETE FROM reports WHERE id IN (SELECT id FROM reports WHERE week_end<now()-interval '12 months' ORDER BY week_end LIMIT 5000);
 DELETE FROM audit_events WHERE id IN (SELECT id FROM audit_events WHERE created_at<now()-interval '12 months' ORDER BY created_at LIMIT 5000);`)

	if e != nil {
		return e
	}
	rows, e := tx.Query(ctx, `SELECT r.id::text FROM requests r WHERE r.finished_at<now()-make_interval(days=>$1) AND NOT EXISTS(SELECT 1 FROM attempts a JOIN reservations v ON v.attempt_id=a.id WHERE a.request_id=r.id AND NOT v.released AND v.hold_until>now()) ORDER BY r.finished_at LIMIT 5000 FOR UPDATE OF r SKIP LOCKED`, s.Config.Limits.MetadataDays)
	if e != nil {
		return e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	if len(ids) > 0 {
		for _, query := range []string{"DELETE FROM batch_items WHERE request_id=ANY($1::uuid[])", "DELETE FROM attempts WHERE request_id=ANY($1::uuid[])", "DELETE FROM requests WHERE id=ANY($1::uuid[])"} {
			if _, e = tx.Exec(ctx, query, ids); e != nil {
				return e
			}
		}
	}
	if _, e = tx.Exec(ctx, `DELETE FROM batches b WHERE b.created_at<now()-make_interval(days=>$1) AND NOT EXISTS(SELECT 1 FROM requests r WHERE r.batch_id=b.id)`, s.Config.Limits.MetadataDays); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s *Store) Delivery(ctx context.Context, tenant, id, outcome string, ms float64) error {
	r, e := s.Request(ctx, tenant, id)
	if e != nil {
		return e
	}
	old := r.Version
	r.Version++
	r.DeliveryOutcome = outcome
	r.Timing.EndToEndMS = &ms
	if r.Quality == "complete" && r.Timing.UpstreamTotalMS != nil {
		rest := ms - *r.Timing.UpstreamTotalMS - r.Timing.QueueMS - r.Timing.RetryWaitMS
		if rest >= 0 {
			r.Timing.GatewayExclusiveMS = &rest
		}
	}
	return s.Save(ctx, r, old)
}
func (s *Store) CancelBatchFlag(ctx context.Context, tenant, id string) error {
	tag, e := s.Pool.Exec(ctx, "UPDATE batches SET cancel_requested=true WHERE tenant_id=$1 AND id::text=$2", tenant, id)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}
func expiry(now time.Time, d time.Duration) time.Time { return now.Add(d) }

// Lock order for every capacity/storage mutation is: admission lock, request
// row, capacity/storage counters, child records. No caller acquires this lock
// after changing a request or a counter (including cleanup and recovery).
func (s *Store) beginCapacityTransaction(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(8314702)"); err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}
