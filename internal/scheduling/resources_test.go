package scheduling

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
)

func TestUseOwnFourThenShareOverflow(t *testing.T) {
	for _, owner := range []string{"a", "b", "c"} {
		t.Run(owner, func(t *testing.T) {
			var grants []domain.Grant
			var domains []quota.Domain
			for _, id := range []string{"a", "b", "c"} {
				grants = append(grants, domain.Grant{ID: id, OwnerID: id, Share: 1, Domains: []string{id}})
				domains = append(domains, quota.Domain{ID: id, RPS: 4, RollingSecond: true, MaxInflight: 4})
			}
			l := quota.New(domains)
			var pool Resources
			now := time.Unix(0, 0)
			used := map[string]int{}
			pick := func() Choice {
				var eligible []int
				for i, g := range grants {
					if ok, _ := l.Eligible(g.Domains, 0, now); ok {
						eligible = append(eligible, i)
					}
				}
				return pool.Choose(owner, grants, eligible, func(domain.Grant) float64 { return 0 })
			}
			for i := 0; i < 12; i++ {
				c := pick()
				if c.Index < 0 || c.Index != pick().Index {
					t.Fatal("reservation advanced rotation")
				}
				g := grants[c.Index]
				if (i < 4) != (g.OwnerID == owner) {
					t.Fatalf("start %d incorrectly used %s", i+1, g.ID)
				}
				id := fmt.Sprint(i)
				if err := l.Reserve(id, g.Domains, 0, now); err != nil {
					t.Fatal(err)
				}
				l.Start(id, now)
				l.Release(id)
				pool.Commit(c)
				used[g.ID]++
				if i >= 4 {
					for _, other := range grants {
						if other.OwnerID != owner && used[other.ID] > (i-4)/2+1 {
							t.Fatal("uneven borrowing", used)
						}
					}
				}
				now = now.Add(60 * time.Millisecond)
			}
			if pick().Index != -1 {
				t.Fatal("exceeded rolling cap")
			}
			now = time.Unix(1, 0)
			if c := pick(); c.Index < 0 || grants[c.Index].OwnerID != owner {
				t.Fatal("did not return to owner")
			}
		})
	}
}

func TestProtectWaitingOwner(t *testing.T) {
	var pool Resources
	gs := []domain.Grant{{ID: "a", OwnerID: "a", Share: 1}, {ID: "b", OwnerID: "b", Share: 1}}
	cost := func(g domain.Grant) float64 {
		if g.OwnerID == "a" {
			return math.Inf(1)
		}
		return 0
	}
	if pool.Choose("c", gs, []int{0, 1}, cost).Index != 1 || pool.Choose("c", gs, []int{0}, cost).Index != -1 {
		t.Fatal("borrowed a waiting owner's grant")
	}
}
