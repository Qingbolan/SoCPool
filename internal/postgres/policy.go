package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"github.com/jackc/pgx/v5"
	"strings"
)

type policyRecord struct {
	ConfigHash string         `json:"config_hash"`
	Grants     []domain.Grant `json:"grants"`
	Domains    []quota.Domain `json:"domains"`
}

func (s *Store) CapturePolicy(ctx context.Context) (string, error) {
	tx, e := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if e != nil {
		return "", e
	}
	defer tx.Rollback(ctx)
	p := policyRecord{ConfigHash: s.Config.Hash}
	rows, e := tx.Query(ctx, "SELECT data FROM grants ORDER BY id")
	if e != nil {
		return "", e
	}
	for rows.Next() {
		var b []byte
		var g domain.Grant
		if e = rows.Scan(&b); e != nil {
			rows.Close()
			return "", e
		}
		if e = json.Unmarshal(b, &g); e != nil {
			rows.Close()
			return "", e
		}
		p.Grants = append(p.Grants, g)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return "", e
	}
	rows, e = tx.Query(ctx, "SELECT config FROM quota_domains WHERE id NOT LIKE 'benchmark:%' ORDER BY id")
	if e != nil {
		return "", e
	}
	for rows.Next() {
		var b []byte
		var d quota.Domain
		if e = rows.Scan(&b); e != nil {
			rows.Close()
			return "", e
		}
		if e = json.Unmarshal(b, &d); e != nil {
			rows.Close()
			return "", e
		}
		p.Domains = append(p.Domains, d)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return "", e
	}
	b, _ := json.Marshal(p)
	sum := sha256.Sum256(b)
	hash := hex.EncodeToString(sum[:])
	if _, e = tx.Exec(ctx, "INSERT INTO config_revisions(hash,data) VALUES($1,$2) ON CONFLICT DO NOTHING", hash, b); e != nil {
		return "", e
	}
	return hash, tx.Commit(ctx)
}
func checkRunPolicy(ctx context.Context, tx pgx.Tx, r domain.Request, g domain.Grant) error {
	if r.RunID == "" {
		return nil
	}
	var valid bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM runs u JOIN config_revisions c ON c.hash=u.data->>'policy_hash'
 WHERE u.id=$1 AND u.tenant_id=$2
 AND c.data->'grants' @> jsonb_build_array(jsonb_build_object('id',$3::text,'version',$4::bigint))
 AND NOT EXISTS(SELECT 1 FROM quota_domains d WHERE d.id=ANY($5::text[])
 AND NOT (c.data->'domains' @> jsonb_build_array(jsonb_build_object('id',d.id,'version',d.version)))))`, r.RunID, r.TenantID, g.ID, g.Version, g.Domains).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return domain.ErrPolicyChanged
	}
	return nil
}
func (s *Store) UpdateDomain(ctx context.Context, actor string, d quota.Domain, version int64) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var b []byte
	if e = tx.QueryRow(ctx, "SELECT config FROM quota_domains WHERE id=$1 AND version=$2 FOR UPDATE", d.ID, version).Scan(&b); e != nil {
		if e == pgx.ErrNoRows {
			return domain.ErrConflict
		}
		return e
	}
	var old quota.Domain
	if e = json.Unmarshal(b, &old); e != nil {
		return e
	}
	if old.WindowSeconds != d.WindowSeconds || strings.HasPrefix(d.ID, "benchmark:") {
		return domain.ErrConflict
	}
	d.Version = version + 1
	b, _ = json.Marshal(d)
	if _, e = tx.Exec(ctx, "UPDATE quota_domains SET config=$2,version=$3 WHERE id=$1", d.ID, b, d.Version); e != nil {
		return e
	}
	audit, _ := json.Marshal(map[string]any{"before": old, "after": d})
	if _, e = tx.Exec(ctx, "INSERT INTO audit_events(actor,action,object_id,data) VALUES($1,'domain.update',$2,$3)", actor, d.ID, audit); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
