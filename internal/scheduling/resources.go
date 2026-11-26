package scheduling

import (
	"math"

	"github.com/Qingbolan/SoCPool/internal/domain"
)

// Resources separates the owner's reserved capacity from shared overflow.
// Choices are committed at the upstream start boundary by the dispatcher's
// single handoff, so failed reservations never consume a turn.
type Resources struct{ credit map[string]float64 }

type Choice struct {
	Index int
	next  map[string]float64
}

// Choose accepts only authorized resources with available capacity.
// An owner's own requests never move the rotation for borrowed capacity.
func (s *Resources) Choose(tenant string, grants []domain.Grant, eligible []int, scarcity func(domain.Grant) float64) Choice {
	for _, i := range eligible {
		if grants[i].OwnerID == tenant {
			return Choice{Index: i}
		}
	}
	choice := Choice{Index: -1}
	var lowest, best, total float64
	for _, i := range eligible {
		g := grants[i]
		cost := scarcity(g)
		if math.IsInf(cost, 1) || (choice.Index >= 0 && cost > lowest) {
			continue
		}
		if choice.Index < 0 || cost < lowest {
			lowest = cost
			total = 0
			choice = Choice{Index: -1, next: make(map[string]float64, len(eligible))}
		}
		total += g.Share
		v := s.credit[g.ID] + g.Share
		choice.next[g.ID] = v
		if choice.Index < 0 || v > best {
			choice.Index, best = i, v
		}
	}
	if choice.Index >= 0 {
		choice.next[grants[choice.Index].ID] -= total
	}
	return choice
}

func (s *Resources) Commit(c Choice) {
	if c.next != nil {
		s.credit = c.next
	}
}
