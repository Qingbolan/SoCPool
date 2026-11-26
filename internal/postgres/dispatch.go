package postgres

import (
	"context"
	"encoding/json"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"time"
)

func (s *Store) Claim(ctx context.Context, r *domain.Request) error {
	next := *r
	old := next.Version
	next.LeaseEpoch++
	if e := next.Transition(domain.Leased, time.Now()); e != nil {
		return e
	}
	if e := s.Save(ctx, next, old); e != nil {
		return e
	}
	*r = next
	return nil
}
func (s *Store) BeginSend(ctx context.Context, r *domain.Request, a domain.Attempt, tokens int64) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var gb []byte
	var version int64
	e = tx.QueryRow(ctx, "SELECT data,version FROM grants WHERE id=$1 FOR SHARE", a.GrantID).Scan(&gb, &version)
	if e != nil {
		return e
	}
	var g domain.Grant
	if e = json.Unmarshal(gb, &g); e != nil {
		return e
	}
	if version != a.PolicyVersion || !g.Allows(*r, time.Now()) {
		return domain.ErrConflict
	}
	if e = checkRunPolicy(ctx, tx, *r, g); e != nil {
		return e
	}
	next := *r
	old := next.Version
	if next.State == domain.Queued {
		next.LeaseEpoch++
		if e = next.Transition(domain.Leased, time.Now()); e != nil {
			return e
		}
	}
	if next.LeaseEpoch != a.LeaseEpoch {
		return domain.ErrConflict
	}
	if e = next.Transition(domain.Sending, time.Now()); e != nil {
		return e
	}
	next.AttemptCount = a.Ordinal
	if e = saveRequest(ctx, tx, next, old); e != nil {
		return e
	}
	ab, _ := json.Marshal(a)
	if _, e = tx.Exec(ctx, "INSERT INTO attempts(id,request_id,tenant_id,ordinal,grant_id,lease_epoch,intent_at,data) VALUES($1,$2,$3,$4,$5,$6,$7,$8)", a.ID, a.RequestID, a.TenantID, a.Ordinal, a.GrantID, a.LeaseEpoch, a.IntentAt, ab); e != nil {
		return e
	}
	for _, id := range a.Domains {
		if _, e = tx.Exec(ctx, "INSERT INTO reservations(attempt_id,domain_id,tokens,created_at,hold_until) VALUES($1,$2,$3,$4,$5)", a.ID, id, tokens, a.IntentAt, s.Config.PendingUntil(r.Endpoint, a.IntentAt)); e != nil {
			return e
		}
	}
	if e = event(ctx, tx, next); e != nil {
		return e
	}
	if e = tx.Commit(ctx); e != nil {
		return e
	}
	*r = next
	return nil
}
func (s *Store) MarkStart(ctx context.Context, a domain.Attempt) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	b, _ := json.Marshal(a)
	tag, e := tx.Exec(ctx, "UPDATE attempts SET start_at=$2,data=$3 WHERE id=$1 AND start_at IS NULL AND lease_epoch=$4", a.ID, a.StartAt, b, a.LeaseEpoch)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	if _, e = tx.Exec(ctx, "UPDATE reservations SET start_at=$2,hold_until=hold_until+($2::timestamptz-created_at) WHERE attempt_id=$1", a.ID, a.StartAt); e != nil {
		return e
	}
	for _, d := range a.Domains {
		if _, e = tx.Exec(ctx, "INSERT INTO usage_events VALUES($1,$2,'start',$3) ON CONFLICT DO NOTHING", a.ID, d, b); e != nil {
			return e
		}
	}
	return tx.Commit(ctx)
}
func (s *Store) CommitOutcome(ctx context.Context, r domain.Request, a domain.Attempt, expected int64, body []byte) error {
	tx, e := s.beginCapacityTransaction(ctx, s.Pool)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if e = saveRequest(ctx, tx, r, expected); e != nil {
		return e
	}
	b, _ := json.Marshal(a)
	var us *int64
	if a.DurationMS != nil {
		us = domain.Ptr(int64(*a.DurationMS * 1000))
	}
	tag, e := tx.Exec(ctx, "UPDATE attempts SET end_at=$2,duration_us=$3,data=$4 WHERE id=$1 AND lease_epoch=$5 AND end_at IS NULL", a.ID, a.EndAt, us, b, a.LeaseEpoch)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	until := s.Config.HoldUntil(r, a)
	if _, e = tx.Exec(ctx, "UPDATE reservations SET released=$2,hold_until=CASE WHEN $2 THEN now() ELSE $3 END WHERE attempt_id=$1", a.ID, until.IsZero(), until); e != nil {
		return e
	}
	for _, d := range a.Domains {
		if _, e = tx.Exec(ctx, "INSERT INTO usage_events VALUES($1,$2,'settled',$3) ON CONFLICT DO NOTHING", a.ID, d, b); e != nil {
			return e
		}
	}
	if r.BatchID != "" && r.State.Terminal() && len(body) > 0 {
		if e = s.capacity(ctx, tx, r.TenantID, 0, int64(len(body)+64)); e != nil {
			return e
		}
		cipher, e := s.Vault.Encrypt(r.TenantID, body)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO results(request_id,tenant_id,ciphertext,expires_at) VALUES($1,$2,$3,$4)", r.ID, r.TenantID, cipher, time.Now().Add(s.Config.Limits.Retention)); e != nil {
			return e
		}
	}
	if r.State.Terminal() {
		if _, e = tx.Exec(ctx, "DELETE FROM payloads WHERE request_id=$1", r.ID); e != nil {
			return e
		}
	}
	if e = event(ctx, tx, r); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

func (s *Store) RestoreLedger(ctx context.Context, l *quota.Ledger) ([]quota.Hold, error) {
	rows, e := s.Pool.Query(ctx, `SELECT v.attempt_id::text,v.domain_id,COALESCE(v.start_at,v.created_at),v.tokens,
        NOT v.released AND v.hold_until>now(),v.hold_until,a.grant_id,r.endpoint
        FROM reservations v JOIN quota_domains q ON q.id=v.domain_id
        JOIN attempts a ON a.id=v.attempt_id JOIN requests r ON r.id=a.request_id
        WHERE COALESCE(v.start_at,v.created_at)>now()-make_interval(secs=>GREATEST(COALESCE((q.config->>'window_seconds')::int,60),60))
        OR (NOT v.released AND v.hold_until>now()) ORDER BY COALESCE(v.start_at,v.created_at)`)
	if e != nil {
		return nil, e
	}
	holds := []quota.Hold{}
	for rows.Next() {
		var id, attemptID, grant, endpoint string
		var at, until time.Time
		var tokens int64
		var hold bool
		if e = rows.Scan(&attemptID, &id, &at, &tokens, &hold, &until, &grant, &endpoint); e != nil {
			rows.Close()
			return nil, e
		}
		l.Restore(id, at, tokens, hold)
		if hold {
			holds = append(holds, quota.Hold{AttemptID: attemptID, Domain: id, Until: until, GrantID: grant, Endpoint: endpoint})
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	rows, e = s.Pool.Query(ctx, "SELECT id,cooldown_until,frozen_reason FROM quota_domains")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var cooldown *time.Time
		var reason *string
		if e = rows.Scan(&id, &cooldown, &reason); e != nil {
			return nil, e
		}
		if reason != nil {
			l.Freeze(id, *reason)
		}
		if cooldown != nil {
			l.Cooldown(id, *cooldown)
		}
	}
	return holds, rows.Err()
}

// Recover runs only after exclusive scheduler leadership; deployment must isolate the old process's network egress.
func (s *Store) Recover(ctx context.Context) error {
	tx, e := s.beginCapacityTransaction(ctx, s.Pool)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "UPDATE exports SET state='failed' WHERE state='generating'"); e != nil {
		return e
	}
	rows, e := tx.Query(ctx, "SELECT data FROM requests WHERE state IN ('queued','retry_wait','leased','sending') FOR UPDATE")
	if e != nil {
		return e
	}
	requests := []domain.Request{}
	for rows.Next() {
		var b []byte
		var r domain.Request
		if e = rows.Scan(&b); e != nil {
			rows.Close()
			return e
		}
		if e = json.Unmarshal(b, &r); e != nil {
			rows.Close()
			return e
		}
		requests = append(requests, r)
	}
	rows.Close()
	for _, r := range requests {
		old := r.Version
		now := time.Now()
		next := r.State
		if r.State == domain.Sending {
			next = domain.Unknown
			r.ErrorCode = "process_interrupted_after_intent"
			r.Quality = "missing"
			r.UpstreamOutcome = "unknown"
			r.Timing.UpstreamTotalMS = nil
		} else if r.Kind != "batch" {
			next = domain.Interrupted
			r.ErrorCode = "synchronous_client_lost"
		} else if r.State == domain.Leased {
			next = domain.Queued
		}
		if next != r.State {
			if e = r.Transition(next, now); e != nil {
				return e
			}
			r.LeaseEpoch++
			if e = saveRequest(ctx, tx, r, old); e != nil {
				return e
			}
			if e = event(ctx, tx, r); e != nil {
				return e
			}
		}
		if next == domain.Unknown {
			ar, e := tx.Query(ctx, "SELECT data FROM attempts WHERE request_id=$1 AND end_at IS NULL", r.ID)
			if e != nil {
				return e
			}
			var attempts []domain.Attempt
			for ar.Next() {
				var b []byte
				var a domain.Attempt
				if e = ar.Scan(&b); e != nil {
					ar.Close()
					return e
				}
				if e = json.Unmarshal(b, &a); e != nil {
					ar.Close()
					return e
				}
				attempts = append(attempts, a)
			}
			ar.Close()
			for _, a := range attempts {
				a.State = domain.Unknown
				a.Quality = "missing"
				a.FailurePhase = "recovery"
				b, _ := json.Marshal(a)
				if _, e = tx.Exec(ctx, "UPDATE attempts SET data=$2 WHERE id=$1", a.ID, b); e != nil {
					return e
				}
			}
		}
	}
	// Bound unconfirmed reservations left by prior processes. An absolute
	// deadline based on settlement cannot be extended by another restart.
	if s.Config.Scheduler.ConfirmedUpstreamMaxExecution == 0 {
		_, e = tx.Exec(ctx, `UPDATE reservations v SET hold_until=LEAST(v.hold_until,b.expires),
             released=LEAST(v.hold_until,b.expires)<=now()
             FROM (SELECT a.id,COALESCE(a.end_at,r.finished_at)+$1::bigint * interval '1 microsecond' expires
                   FROM attempts a JOIN requests r ON r.id=a.request_id WHERE r.finished_at IS NOT NULL) b
             WHERE v.attempt_id=b.id AND NOT v.released`, s.Config.UnknownHold().Microseconds())
		if e != nil {
			return e
		}
	}
	_, e = tx.Exec(ctx, "UPDATE mail_outbox SET state='delivery_unknown',updated_at=now() WHERE state='sending'")
	if e != nil {
		return e
	}
	return tx.Commit(ctx)
}
