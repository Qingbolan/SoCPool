package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"github.com/Qingbolan/SoCPool/internal/reporting"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

func (s *Store) CreateExperiment(ctx context.Context, tenant, name string) (domain.Experiment, error) {
	e := domain.Experiment{ID: domain.NewID(), TenantID: tenant, Name: name, CreatedAt: time.Now()}
	_, err := s.Pool.Exec(ctx, "INSERT INTO experiments(id,tenant_id,name,created_at) VALUES($1,$2,$3,$4)", e.ID, tenant, name, e.CreatedAt)
	return e, err
}

func (s *Store) ExperimentExists(ctx context.Context, tenant, id string) error {
	var yes bool
	e := s.Pool.QueryRow(ctx, "SELECT true FROM experiments WHERE tenant_id=$1 AND id::text=$2", tenant, id).Scan(&yes)
	return notFound(e)
}
func (s *Store) Run(ctx context.Context, tenant, id string) (domain.Run, error) {
	var r domain.Run
	var b []byte
	e := s.Pool.QueryRow(ctx, "SELECT data FROM runs WHERE tenant_id=$1 AND id::text=$2", tenant, id).Scan(&b)
	if e == nil {
		e = json.Unmarshal(b, &r)
	}
	return r, notFound(e)
}

func (s *Store) CreateRun(ctx context.Context, r domain.Run, methods map[string]quota.Domain) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	b, _ := json.Marshal(r)
	_, e = tx.Exec(ctx, "INSERT INTO runs(id,tenant_id,experiment_id,data,created_at) VALUES($1,$2,$3,$4,$5)", r.ID, r.TenantID, r.ExperimentID, b, r.CreatedAt)
	if e != nil {
		return e
	}
	for method, d := range methods {
		d.ID = "benchmark:" + r.ID + ":" + method
		b, _ := json.Marshal(d)
		if _, e = tx.Exec(ctx, "INSERT INTO quota_domains(id,config) VALUES($1,$2)", d.ID, b); e != nil {
			return e
		}
	}
	return tx.Commit(ctx)
}
func (s *Store) Domains(ctx context.Context) ([]quota.Domain, error) {
	rows, e := s.Pool.Query(ctx, "SELECT config FROM quota_domains ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []quota.Domain{}
	for rows.Next() {
		var b []byte
		var d quota.Domain
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &d); e != nil {
			return nil, e
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s *Store) FinishRun(ctx context.Context, tenant, id string, wall float64, samples int, status string) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var b []byte
	e = tx.QueryRow(ctx, "SELECT data FROM runs WHERE tenant_id=$1 AND id::text=$2 FOR UPDATE", tenant, id).Scan(&b)
	if e != nil {
		return notFound(e)
	}
	var r domain.Run
	if e = json.Unmarshal(b, &r); e != nil {
		return e
	}
	if r.FinishedAt != nil {
		if *r.ClientWallMS != wall || *r.Samples != samples || r.Status != status {
			return domain.ErrConflict
		}
		return nil
	}
	r.ClientWallMS = &wall
	r.Samples = &samples
	r.Status = status
	r.FinishedAt = domain.Ptr(time.Now())
	b, _ = json.Marshal(r)
	if _, e = tx.Exec(ctx, "UPDATE runs SET data=$3 WHERE tenant_id=$1 AND id=$2", tenant, id, b); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s *Store) Snapshot(ctx context.Context, tenant string, f reporting.Filter) (reporting.Snapshot, error) {
	snap := reporting.Snapshot{ID: domain.NewID(), Filter: f, Requests: []domain.Request{}, Attempts: []domain.Attempt{}, Runs: []domain.Run{}, PolicyHash: s.Config.Hash}
	tx, e := s.Reports.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		return snap, e
	}
	defer tx.Rollback(ctx)
	if e = tx.QueryRow(ctx, "SELECT transaction_timestamp()").Scan(&snap.AsOf); e != nil {
		return snap, e
	}
	const predicate = `r.tenant_id=$1 AND ($2='' OR r.run_id::text=$2) AND ($3='' OR r.data->>'experiment_id'=$3) AND ($4='' OR r.model=$4) AND ($5='' OR r.data->>'method_id'=$5) AND ($6='' OR r.data->>'mode'=$6) AND ($7='' OR r.state=$7) AND r.created_at >= $8 AND r.created_at < $9`
	args := []any{tenant, f.RunID, f.ExperimentID, f.Model, f.Method, f.Mode, f.State, f.From, f.To}
	rows, e := tx.Query(ctx, "SELECT r.data FROM requests r WHERE "+predicate+" ORDER BY r.created_at,r.id LIMIT 100001", args...)
	if e != nil {
		return snap, e
	}
	for rows.Next() {
		var b []byte
		var r domain.Request
		if e = rows.Scan(&b); e != nil {
			rows.Close()
			return snap, e
		}
		if e = json.Unmarshal(b, &r); e != nil {
			rows.Close()
			return snap, e
		}
		snap.Requests = append(snap.Requests, r)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return snap, e
	}
	if len(snap.Requests) > 100000 {
		return snap, errors.New("snapshot_limit_use_smaller_window")
	}
	attemptPredicate := predicate
	if f.AttemptWindow {
		attemptPredicate = strings.ReplaceAll(attemptPredicate, "r.created_at", "COALESCE(a.start_at,a.intent_at)")
	}
	rows, e = tx.Query(ctx, "SELECT a.data FROM attempts a JOIN requests r ON r.id=a.request_id AND r.tenant_id=a.tenant_id WHERE "+attemptPredicate+" ORDER BY a.intent_at,a.id LIMIT 200001", args...)
	if e != nil {
		return snap, e
	}
	for rows.Next() {
		var b []byte
		var a domain.Attempt
		if e = rows.Scan(&b); e != nil {
			rows.Close()
			return snap, e
		}
		if e = json.Unmarshal(b, &a); e != nil {
			rows.Close()
			return snap, e
		}
		snap.Attempts = append(snap.Attempts, a)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return snap, e
	}
	rows, e = tx.Query(ctx, "SELECT data FROM runs WHERE tenant_id=$1 AND ($2='' OR id::text=$2) AND ($3='' OR experiment_id::text=$3)", tenant, f.RunID, f.ExperimentID)
	if e != nil {
		return snap, e
	}
	for rows.Next() {
		var b []byte
		var r domain.Run
		if e = rows.Scan(&b); e != nil {
			rows.Close()
			return snap, e
		}
		if e = json.Unmarshal(b, &r); e != nil {
			rows.Close()
			return snap, e
		}
		snap.Runs = append(snap.Runs, r)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return snap, e
	}
	if len(snap.Attempts) > 200000 {
		return snap, errors.New("snapshot_limit_use_smaller_window")
	}
	snap.Contribution, e = contribution(ctx, tx, tenant, f.From, f.To)
	if e != nil {
		return snap, e
	}
	if e = tx.QueryRow(ctx, "SELECT count(*) FROM requests WHERE tenant_id=$1 AND finished_at >= $2 AND finished_at < $3", tenant, f.From, f.To).Scan(&snap.CompletedInWindow); e != nil {
		return snap, e
	}
	return snap, tx.Commit(ctx)
}

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func contribution(ctx context.Context, db rowQuerier, tenant string, from, to time.Time) (map[string]any, error) {
	var self, borrowed, project, lent int
	if tenant == "" {
		err := db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE data->>'owner_snapshot'=tenant_id),count(*) FILTER(WHERE COALESCE(data->>'owner_snapshot','') NOT IN ('',tenant_id)),count(*) FILTER(WHERE COALESCE(data->>'owner_snapshot','')='') FROM attempts WHERE tenant_id<>'__system' AND start_at >= $1 AND start_at < $2`, from, to).Scan(&self, &borrowed, &project)
		return map[string]any{"self": self, "borrowed": borrowed, "lent": borrowed, "project_used": project, "consumption": self + borrowed + project, "contribution": self + borrowed, "unit": "attempt_starts", "from": from, "to": to}, err
	}
	err := db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE tenant_id=$1 AND data->>'owner_snapshot'=$1),count(*) FILTER(WHERE tenant_id=$1 AND COALESCE(data->>'owner_snapshot','') NOT IN ('',$1)),count(*) FILTER(WHERE tenant_id=$1 AND COALESCE(data->>'owner_snapshot','')=''),count(*) FILTER(WHERE tenant_id<>$1 AND data->>'owner_snapshot'=$1) FROM attempts WHERE tenant_id<>'__system' AND start_at >= $2 AND start_at < $3`, tenant, from, to).Scan(&self, &borrowed, &project, &lent)
	return map[string]any{"self": self, "borrowed": borrowed, "project_used": project, "lent": lent, "consumption": self + borrowed + project, "contribution": self + lent, "unit": "attempt_starts", "from": from, "to": to}, err
}
