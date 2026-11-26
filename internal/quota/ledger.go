// Package quota implements atomic multi-domain reservation; the dispatcher is its sole writer.
package quota

import (
	"fmt"
	"math"
	"time"
)

type Domain struct {
	RollingSecond bool    `json:"rolling_second,omitempty" yaml:"rolling_second"`
	ID            string  `json:"id" yaml:"id"`
	RPS           float64 `json:"starts_per_second" yaml:"starts_per_second"`
	MaxInflight   int     `json:"max_inflight" yaml:"max_inflight"`
	WindowSeconds int     `json:"window_seconds" yaml:"window_seconds"`
	WindowStarts  int     `json:"window_starts" yaml:"window_starts"`
	TokenLimit    int64   `json:"token_limit" yaml:"token_limit"`
	Source        string  `json:"source" yaml:"source"`
	Version       int64   `json:"version" yaml:"version"`
}
type entry struct {
	at     time.Time
	tokens int64
}
type bucket struct {
	config   Domain
	next     time.Time
	inflight int
	events   []entry
	frozen   bool
	reason   string
	cooldown time.Time
}
type Hold struct {
	AttemptID string
	Domain    string
	GrantID   string
	Endpoint  string
	Until     time.Time
}

type Reservation struct {
	ID      string
	Domains []string
	Tokens  int64
	Started bool
}
type Ledger struct {
	domains      map[string]*bucket
	reservations map[string]*Reservation
}

func New(domains []Domain) *Ledger {
	l := &Ledger{domains: map[string]*bucket{}, reservations: map[string]*Reservation{}}
	for _, d := range domains {
		l.domains[d.ID] = &bucket{config: d}
	}
	return l
}
func (l *Ledger) Add(d Domain) {
	if _, ok := l.domains[d.ID]; !ok {
		l.domains[d.ID] = &bucket{config: d}
	}
}

// Reconfigure preserves outstanding reservations and the current contract window.
// A rate increase never refunds starts or catches up missed time.
func (l *Ledger) Reconfigure(d Domain) {
	b := l.domains[d.ID]
	if b == nil {
		return
	}
	b.config = d
	b.updateNext()
}

func (d Domain) ValidRate() bool {
	return d.RPS > 0 && !math.IsInf(d.RPS, 0) && (!d.RollingSecond || math.Trunc(d.RPS) == d.RPS)
}

// Paced domains space starts. A rolling domain allows a burst of RPS starts,
// then waits until the oldest of the last RPS starts leaves the one-second window.
func (b *bucket) updateNext() {
	n := len(b.events)
	if n == 0 || b.config.RPS <= 0 {
		return
	}
	var next time.Time
	if b.config.RollingSecond {
		if float64(n) < b.config.RPS {
			return
		}
		next = b.events[n-int(b.config.RPS)].at.Add(time.Second)
	} else {
		next = b.events[n-1].at.Add(time.Duration(float64(time.Second) / b.config.RPS))
	}
	if next.After(b.next) {
		b.next = next
	}
}
func (l *Ledger) prune(b *bucket, now time.Time) {
	w := time.Duration(b.config.WindowSeconds) * time.Second
	if w <= 0 {
		w = time.Minute
	}
	i := 0
	for i < len(b.events) && !b.events[i].at.After(now.Add(-w)) {
		i++
	}
	b.events = b.events[i:]
}
func (l *Ledger) Eligible(ids []string, tokens int64, now time.Time) (bool, string) {
	for _, id := range ids {
		b := l.domains[id]
		if b == nil {
			return false, "unknown_domain"
		}
		l.prune(b, now)
		if b.frozen {
			return false, b.reason
		}
		if now.Before(b.cooldown) {
			return false, "cooldown"
		}
		if now.Before(b.next) {
			return false, "rate"
		}
		if b.config.MaxInflight > 0 && b.inflight >= b.config.MaxInflight {
			return false, "concurrency"
		}
		if b.config.WindowStarts > 0 && len(b.events) >= b.config.WindowStarts {
			return false, "window"
		}
		if b.config.TokenLimit > 0 {
			if tokens <= 0 {
				return false, "token_upper_bound_required"
			}
			var n int64
			for _, e := range b.events {
				n += e.tokens
			}
			for _, r := range l.reservations {
				if !r.Started {
					for _, d := range r.Domains {
						if d == id {
							n += r.Tokens
						}
					}
				}
			}
			if n+tokens > b.config.TokenLimit {
				return false, "token_budget"
			}
		}
	}
	return true, ""
}
func (l *Ledger) Reserve(id string, ids []string, tokens int64, now time.Time) error {
	if _, ok := l.reservations[id]; ok {
		return fmt.Errorf("duplicate_reservation")
	}
	if ok, why := l.Eligible(ids, tokens, now); !ok {
		return fmt.Errorf("%s", why)
	}
	seen := map[string]bool{}
	for _, d := range ids {
		if seen[d] {
			return fmt.Errorf("duplicate_domain")
		}
		seen[d] = true
	}
	for _, d := range ids {
		l.domains[d].inflight++
	}
	l.reservations[id] = &Reservation{ID: id, Domains: ids, Tokens: tokens}
	return nil
}
func (l *Ledger) Start(id string, now time.Time) {
	r := l.reservations[id]
	if r == nil || r.Started {
		return
	}
	r.Started = true
	for _, d := range r.Domains {
		b := l.domains[d]
		b.events = append(b.events, entry{now, r.Tokens})
		b.updateNext()
	}
}
func (l *Ledger) Release(id string) {
	r := l.reservations[id]
	if r == nil {
		return
	}
	for _, d := range r.Domains {
		l.domains[d].inflight--
	}
	delete(l.reservations, id)
}
func (l *Ledger) Freeze(id, reason string) {
	if b := l.domains[id]; b != nil {
		b.frozen = true
		b.reason = reason
	}
}
func (l *Ledger) Cooldown(id string, until time.Time) {
	if b := l.domains[id]; b != nil && until.After(b.cooldown) {
		b.cooldown = until
	}
}
func (l *Ledger) Restore(id string, at time.Time, tokens int64, hold bool) {
	if b := l.domains[id]; b != nil {
		b.events = append(b.events, entry{at, tokens})
		b.updateNext()
		if hold {
			b.inflight++
		}
	}
}
func (l *Ledger) ReleaseHold(id string) {
	if b := l.domains[id]; b != nil && b.inflight > 0 {
		b.inflight--
	}
}
func (l *Ledger) Status(now time.Time) []map[string]any {
	out := []map[string]any{}
	for _, b := range l.domains {
		l.prune(b, now)
		out = append(out, map[string]any{"id": b.config.ID, "starts_per_second": b.config.RPS, "inflight": b.inflight, "max_inflight": b.config.MaxInflight, "frozen": b.frozen, "reason": b.reason, "cooldown_until": b.cooldown, "next_at": b.next})
	}
	return out
}

func (l *Ledger) Resume(id string) {
	if b := l.domains[id]; b != nil {
		b.frozen = false
		b.reason = ""
		b.cooldown = time.Time{}
	}
}

// Detach preserves uncertain remote concurrency while releasing reservation ownership.
func (l *Ledger) Detach(id string) { delete(l.reservations, id) }

// Restriction only checks upstream-imposed holds. Normal pacing and in-flight
// contention belong in the fair queue, even when all slots are in use.
func (l *Ledger) Restriction(ids []string, now time.Time) (frozen bool, until time.Time) {
	for _, id := range ids {
		b := l.domains[id]
		if b == nil {
			continue
		}
		if b.frozen {
			return true, time.Time{}
		}
		if b.cooldown.After(now) && b.cooldown.After(until) {
			until = b.cooldown
		}
	}
	return false, until
}
