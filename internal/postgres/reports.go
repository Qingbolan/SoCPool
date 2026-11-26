package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/mail"
	"github.com/Qingbolan/SoCPool/internal/reporting"
	"github.com/jackc/pgx/v5"
	"time"
)

func Week(now time.Time, location *time.Location) (time.Time, time.Time) {
	n := now.In(location)
	day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, location)
	offset := (int(day.Weekday()) + 6) % 7
	end := day.AddDate(0, 0, -offset)
	return end.AddDate(0, 0, -7), end
}
func (s *Store) GenerateReports(ctx context.Context, now time.Time, manual bool) (int, error) {
	loc, _ := time.LoadLocation(s.Config.Timezone)
	start, end := Week(now, loc)
	if !manual && now.Before(end.Add(9*time.Hour)) {
		start = start.AddDate(0, 0, -7)
		end = end.AddDate(0, 0, -7)
	}
	rows, e := s.Reports.Query(ctx, "SELECT id,created_at,role FROM tenants WHERE reports_enabled=true AND email<>''")
	if e != nil {
		return 0, e
	}
	type member struct {
		id      string
		role    string
		created time.Time
	}
	members := []member{}
	for rows.Next() {
		var m member
		if e = rows.Scan(&m.id, &m.created, &m.role); e != nil {
			rows.Close()
			return 0, e
		}
		members = append(members, m)
	}
	rows.Close()
	count := 0
	for _, m := range members {
		scope := "personal"
		tenant := m.id
		if m.role == "admin" {
			scope = "pool"
			tenant = ""
		}
		first, _ := Week(m.created, loc)
		if first.Before(start.AddDate(0, 0, -52*7)) {
			first = start.AddDate(0, 0, -52*7)
		}
		if manual {
			first = start
		}
		for from := first; !from.After(start); from = from.AddDate(0, 0, 7) {
			to := from.AddDate(0, 0, 7)

			version := 1
			var previous []byte
			var previousAsOf time.Time
			e = s.Reports.QueryRow(ctx, "SELECT version,as_of,data FROM reports WHERE recipient_id=$1 AND week_start=$2 ORDER BY version DESC LIMIT 1", m.id, from).Scan(&version, &previousAsOf, &previous)
			if e != nil && e != pgx.ErrNoRows {
				return count, e
			}
			if e == nil {
				var changed bool
				if e = s.Reports.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM requests WHERE ($1='' OR tenant_id=$1) AND created_at >= $2 AND created_at < $3 AND finished_at>$4) OR EXISTS(SELECT 1 FROM attempts WHERE ($1='' OR tenant_id=$1) AND COALESCE(start_at,intent_at)>=$2 AND COALESCE(start_at,intent_at)<$3 AND end_at>$4) OR EXISTS(SELECT 1 FROM audit_events v JOIN attempts a ON a.id::text=v.object_id WHERE v.action='attempt.reconcile' AND ($1='' OR a.tenant_id=$1) AND COALESCE(a.start_at,a.intent_at)>=$2 AND COALESCE(a.start_at,a.intent_at)<$3 AND v.created_at>$4)`, tenant, from, to, previousAsOf).Scan(&changed); e != nil {
					return count, e
				}
				if !changed && !manual {
					continue
				}
				version++
			}

			snap, stats, e := s.aggregate(ctx, tenant, reporting.Filter{From: from, To: to, AttemptWindow: true}, "upstream_latency_ms", m.role == "admin", false)
			if e != nil {
				return count, e
			}
			contrib := snap.Contribution
			data, _ := json.Marshal(map[string]any{"scope": scope, "stats": stats, "contribution": contrib, "timezone": s.Config.Timezone, "version": version, "policy_hash": snap.PolicyHash, "week_start": from, "week_end": to, "as_of": snap.AsOf, "usage_basis": "attempt_start_at", "logical_basis": "accepted_at", "completed_in_window": snap.CompletedInWindow})
			if previous != nil && sameReport(previous, data) {
				continue
			}
			tx, e := s.Reports.Begin(ctx)
			if e != nil {
				return count, e
			}
			id := domain.NewID()
			tag, e := tx.Exec(ctx, "INSERT INTO reports(id,recipient_id,week_start,week_end,version,as_of,data) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING", id, m.id, from, to, version, snap.AsOf, data)
			if e == nil && tag.RowsAffected() == 1 {
				_, e = tx.Exec(ctx, "INSERT INTO mail_outbox(report_id,message_id) VALUES($1,$2)", id, id+"@socpool.local")
				count++
			}
			if e != nil {
				tx.Rollback(ctx)
				return count, e
			}
			if e = tx.Commit(ctx); e != nil {
				return count, e
			}
		}
	}
	return count, nil
}
func (s *Store) DeliverOne(ctx context.Context, d *mail.Delivery) error {
	tx, e := s.Reports.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	var id, email, messageID string
	var data []byte
	var from, to time.Time
	var attempts int
	e = tx.QueryRow(ctx, `SELECT o.report_id::text,t.email,o.message_id,r.data,r.week_start,r.week_end,o.attempts FROM mail_outbox o JOIN reports r ON r.id=o.report_id JOIN tenants t ON t.id=r.recipient_id WHERE o.state='pending' AND o.next_at<=now() AND t.reports_enabled=true AND t.email<>'' ORDER BY o.next_at FOR UPDATE OF o SKIP LOCKED LIMIT 1`).Scan(&id, &email, &messageID, &data, &from, &to, &attempts)
	if e == pgx.ErrNoRows {
		return nil
	}
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "UPDATE mail_outbox SET state='sending',attempts=attempts+1,updated_at=now() WHERE report_id=$1", id); e != nil {
		return e
	}
	if e = tx.Commit(ctx); e != nil {
		return e
	}
	// The report stores aggregates only. The receiver and subscription were checked during claiming.
	subject := fmt.Sprintf("SoCPool weekly usage | %s to %s", from.Format("2006-01-02"), to.Format("2006-01-02"))
	body := mail.Render(data, s.Config.PublicURL)
	uncertain, sendErr := d.Send(ctx, email, subject, messageID, body)
	state := "sent"
	receipt := "SMTP accepted"
	next := time.Now()
	if sendErr != nil {
		receipt = "SMTP delivery failed"
		if uncertain {
			state = "delivery_unknown"
		} else if attempts >= 4 {
			state = "needs_attention"
		} else {
			state = "pending"
			next = next.Add(time.Duration(1<<attempts) * time.Minute)
		}
	}
	_, e = s.Reports.Exec(ctx, "UPDATE mail_outbox SET state=$2,receipt=$3,next_at=$4,updated_at=now() WHERE report_id=$1 AND state='sending'", id, state, receipt, next)
	return e
}

func sameReport(a, b []byte) bool {
	var left, right map[string]any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	for _, m := range []map[string]any{left, right} {
		delete(m, "as_of")
		delete(m, "version")
		if stats, ok := m["stats"].(map[string]any); ok {
			delete(stats, "as_of")
			delete(stats, "snapshot_id")
			delete(stats, "snapshot_version")
		}
	}
	x, _ := json.Marshal(left)
	y, _ := json.Marshal(right)
	return string(x) == string(y)
}
