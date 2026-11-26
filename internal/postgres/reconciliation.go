package postgres

import (
	"context"
	"encoding/json"
	"github.com/Qingbolan/SoCPool/internal/domain"
)

// Reconcile preserves the immutable logical outcome. Verified usage and remote
// concurrency release are separate, audited facts; this never authorizes replay.
func (s *Store) Reconcile(ctx context.Context, actor, id, evidence string, usage *domain.Usage, release bool) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var raw []byte
	var state domain.State
	e = tx.QueryRow(ctx, "SELECT a.data,r.state FROM attempts a JOIN requests r ON r.id=a.request_id WHERE a.id::text=$1 FOR UPDATE OF a", id).Scan(&raw, &state)
	if e != nil {
		return notFound(e)
	}
	if !state.Terminal() {
		return domain.ErrConflict
	}
	var a domain.Attempt
	if e = json.Unmarshal(raw, &a); e != nil {
		return e
	}
	if usage != nil {
		a.Usage = *usage
		a.Usage.Source = "reconciled_provider"
		raw, _ = json.Marshal(a)
		if _, e = tx.Exec(ctx, "UPDATE attempts SET data=$2 WHERE id=$1", a.ID, raw); e != nil {
			return e
		}
	}
	if release {
		if _, e = tx.Exec(ctx, "UPDATE reservations SET released=true,hold_until=now() WHERE attempt_id=$1", a.ID); e != nil {
			return e
		}
	}
	audit, _ := json.Marshal(map[string]any{"evidence": evidence, "release_inflight": release, "usage": usage})
	if _, e = tx.Exec(ctx, "INSERT INTO audit_events(actor,action,object_id,data) VALUES($1,'attempt.reconcile',$2,$3)", actor, a.ID, audit); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "INSERT INTO events(tenant_id,request_id,kind) VALUES($1,$2,'reconciled')", a.TenantID, a.RequestID); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
