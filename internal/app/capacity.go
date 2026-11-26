package app

import (
	"time"

	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
)

// Slots are keyed by attempt, never by the number of quota domains it touches.
// Dispatch, recovery, expiry and explicit reconciliation run on the same owner.
type held struct {
	domains []string
	until   time.Time
}

func (d *Dispatcher) Hold(h quota.Hold) {
	entry := d.holds[h.AttemptID]
	entry.domains = append(entry.domains, h.Domain)
	entry.until = h.Until
	d.holds[h.AttemptID] = entry
	d.occupy(h.AttemptID, h.Endpoint, h.GrantID)
}

func (d *Dispatcher) releaseHold(attempt string) {
	h, ok := d.holds[attempt]
	if !ok {
		return
	}
	for _, id := range h.domains {
		d.ledger.ReleaseHold(id)
	}
	delete(d.embeddings, attempt)
	delete(d.holds, attempt)
}

func (d *Dispatcher) occupy(attempt, endpoint, grant string) {
	if endpoint == config.EmbeddingsPath {
		d.embeddings[attempt] = grant
	}
}

func (d *Dispatcher) eligible(r domain.Request, g domain.Grant, now time.Time) bool {
	if !g.Allows(r, now) {
		return false
	}
	if p := d.cfg.Embeddings; p != nil && r.Endpoint == config.EmbeddingsPath {
		if len(d.embeddings) >= p.MaxInflight {
			return false
		}
		count := 0
		for _, grant := range d.embeddings {
			if grant == g.ID {
				count++
			}
		}
		if count >= p.MaxPerGrant {
			return false
		}
	}
	ok, _ := d.ledger.Eligible(d.domains(r, g), r.ReservationTokens, now)
	return ok
}
