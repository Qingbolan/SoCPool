package scheduling

import (
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"testing"
)

func add(q *FairQueue, tenant, model string, n int) {
	for i := 0; i < n; i++ {
		q.Add(domain.Request{ID: fmt.Sprintf("%s-%s-%d", tenant, model, i), TenantID: tenant, Model: model})
	}
}
func TestEveryContiguousSequenceIsFair(t *testing.T) {
	q := New()
	for _, x := range []string{"a", "b", "c", "d"} {
		add(q, x, "m", 100)
	}
	seq := []string{}
	for i := 0; i < 400; i++ {
		r := q.Candidates()[0]
		seq = append(seq, r.TenantID)
		q.Remove(r.ID, true)
	}
	for start := range seq {
		counts := map[string]int{"a": 0, "b": 0, "c": 0, "d": 0}
		for end := start; end < len(seq); end++ {
			counts[seq[end]]++
			lo, hi := 1000, 0
			for _, n := range counts {
				if n < lo {
					lo = n
				}
				if n > hi {
					hi = n
				}
			}
			if hi-lo > 1 {
				t.Fatalf("unfair contiguous [%d,%d]: %v", start, end, counts)
			}
		}
	}
}
func TestBorrowAndReclaimWithoutCredit(t *testing.T) {
	q := New()
	add(q, "a", "m", 100)
	for i := 0; i < 16; i++ {
		r := q.Candidates()[0]
		if r.TenantID != "a" {
			t.Fatal(r)
		}
		q.Remove(r.ID, true)
	}
	for _, x := range []string{"b", "c", "d"} {
		add(q, x, "m", 10)
	}
	counts := map[string]int{}
	for i := 0; i < 16; i++ {
		r := q.Candidates()[0]
		counts[r.TenantID]++
		q.Remove(r.ID, true)
	}
	for _, x := range []string{"a", "b", "c", "d"} {
		if counts[x] != 4 {
			t.Fatal(counts)
		}
	}
}
func TestModelAndBatchSplittingDoesNotBuyTurns(t *testing.T) {
	q := New()
	add(q, "a", "m1", 30)
	add(q, "a", "m2", 30)
	add(q, "b", "m1", 60)
	counts := map[string]int{}
	models := map[string]int{}
	for i := 0; i < 100; i++ {
		r := q.Candidates()[0]
		counts[r.TenantID]++
		if r.TenantID == "a" {
			models[r.Model]++
		}
		q.Remove(r.ID, true)
	}
	if counts["a"] != 50 || counts["b"] != 50 || models["m1"] != 25 || models["m2"] != 25 {
		t.Fatal(counts, models)
	}
}
func TestPeekDoesNotConsumeTurnAndCancellationPreservesSuccessor(t *testing.T) {
	q := New()
	for _, x := range []string{"a", "b", "c"} {
		add(q, x, "m", 1)
	}
	first := q.Candidates()[0]
	for i := 0; i < 10; i++ {
		if q.Candidates()[0].ID != first.ID {
			t.Fatal("peek changed turn")
		}
	}
	q.Remove(first.ID, true)
	if q.Candidates()[0].TenantID != "b" {
		t.Fatal("successor skipped")
	}
	q.Remove(q.Candidates()[0].ID, false)
	if q.Candidates()[0].TenantID != "c" {
		t.Fatal("cancel skipped successor")
	}
}
