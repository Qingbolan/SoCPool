package app

import (
	"context"
	"time"

	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/upstream"
)

// Called only on the dispatcher loop. A nil request checks the whole pool.
// A frozen route must never hide a working route or a shorter cooldown.
func (d *Dispatcher) restriction(r *domain.Request, now time.Time) (string, time.Time) {
	var earliest time.Time
	matched := false
	for _, g := range d.grants {
		if r != nil {
			if !g.Allows(*r, now) {
				continue
			}
		} else if g.Status != "active" || !g.ExpiresAt.After(now) {
			continue
		}
		matched = true
		frozen, until := d.ledger.Restriction(g.Domains, now)
		if frozen {
			continue
		}
		if until.IsZero() {
			return "", time.Time{}
		}
		if earliest.IsZero() || until.Before(earliest) {
			earliest = until
		}
	}
	if !matched {
		return "route_unavailable", time.Time{}
	}
	if !earliest.IsZero() {
		return "quota_cooldown", earliest
	}
	return "quota_frozen", time.Time{}
}

func (d *Dispatcher) rejectWaiting(ctx context.Context, p *pending, now time.Time, code string, until time.Time) {
	r := &p.request
	old := r.Version
	if err := r.Transition(domain.Failed, now); err != nil {
		d.fail(err)
		return
	}
	r.ErrorCode = code
	r.UpstreamOutcome = "not_started"
	r.Timing.QueueMS = domain.Millis(now.Sub(r.AcceptedAt))
	if err := d.store.Save(ctx, *r, old); err != nil {
		d.fail(err)
		return
	}
	d.queue.Remove(r.ID, false)
	d.deliver(p, upstream.Outcome{State: domain.Failed, ErrorCode: code, RetryAt: until})
	delete(d.items, r.ID)
}
