// Package scheduling owns tenant turns. Neither batch IDs nor model groups add tenant weight.
package scheduling

import "github.com/Qingbolan/SoCPool/internal/domain"

type tenantQueue struct {
	groups []string
	queues map[string][]domain.Request
	cursor int
}
type FairQueue struct {
	tenants []string
	queues  map[string]*tenantQueue
	cursor  int
	length  int
}

func New() *FairQueue               { return &FairQueue{queues: map[string]*tenantQueue{}} }
func group(r domain.Request) string { return r.Model + ":" + r.Mode + ":" + r.Endpoint }
func (q *FairQueue) Add(r domain.Request) {
	t := q.queues[r.TenantID]
	if t == nil {
		t = &tenantQueue{queues: map[string][]domain.Request{}}
		q.queues[r.TenantID] = t
		q.tenants = append(q.tenants, r.TenantID)
	}
	g := group(r)
	if len(t.queues[g]) == 0 {
		t.groups = append(t.groups, g)
	}
	t.queues[g] = append(t.queues[g], r)
	q.length++
}

// Candidates returns at most one head per subqueue in turn order, without advancing a cursor.
func (q *FairQueue) Candidates() []domain.Request {
	out := []domain.Request{}
	for i := 0; i < len(q.tenants); i++ {
		t := q.queues[q.tenants[(q.cursor+i)%len(q.tenants)]]
		for j := 0; j < len(t.groups); j++ {
			g := t.groups[(t.cursor+j)%len(t.groups)]
			out = append(out, t.queues[g][0])
		}
	}
	return out
}
func (q *FairQueue) Remove(id string, commit bool) bool {
	for ti, tid := range q.tenants {
		t := q.queues[tid]
		for gi, g := range t.groups {
			for ri, r := range t.queues[g] {
				if r.ID != id {
					continue
				}
				t.queues[g] = append(t.queues[g][:ri], t.queues[g][ri+1:]...)
				q.length--
				if commit {
					q.cursor = (ti + 1) % len(q.tenants)
					t.cursor = (gi + 1) % len(t.groups)
				}
				if len(t.queues[g]) == 0 {
					delete(t.queues, g)
					t.groups = append(t.groups[:gi], t.groups[gi+1:]...)
					if gi < t.cursor {
						t.cursor--
					}
					if len(t.groups) > 0 {
						t.cursor %= len(t.groups)
					}
				}
				if len(t.groups) == 0 {
					delete(q.queues, tid)
					q.tenants = append(q.tenants[:ti], q.tenants[ti+1:]...)
					if ti < q.cursor {
						q.cursor--
					}
					if len(q.tenants) > 0 {
						q.cursor %= len(q.tenants)
					} else {
						q.cursor = 0
					}
				}
				return true
			}
		}
	}
	return false
}
func (q *FairQueue) Len() int { return q.length }
