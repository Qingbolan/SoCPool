package reporting

import (
	"github.com/Qingbolan/SoCPool/internal/domain"
	"testing"
	"time"
)

func TestParallelFixtureAndMissingMeasurements(t *testing.T) {
	start := time.Unix(0, 0)
	end := start.Add(5 * time.Second)
	snap := Snapshot{}
	for i := 0; i < 4; i++ {
		snap.Attempts = append(snap.Attempts, domain.Attempt{StartAt: &start, EndAt: &end, DurationMS: domain.Ptr(5000.0), Quality: "complete", ProcessEpoch: "p"})
		snap.Requests = append(snap.Requests, domain.Request{State: domain.Succeeded, Timing: domain.Timing{UpstreamLatencyMS: domain.Ptr(5000.0)}})
	}
	stats := snap.Stats("upstream_latency_ms")
	p := stats["parallelism"].(map[string]any)
	if *p["cumulative_api_ms"].(*float64) != 20000 || *p["api_active_ms"].(*float64) != 5000 || *p["effective_parallelism"].(*float64) != 4 {
		t.Fatal(p)
	}
	snap.Attempts[0].DurationMS = nil
	snap.Attempts[0].EndAt = nil
	p = snap.Stats("upstream_latency_ms")["parallelism"].(map[string]any)
	if p["cumulative_api_ms"].(*float64) != nil || p["effective_parallelism"].(*float64) != nil || p["duration_missing_count"] != 1 {
		t.Fatal("missing replaced with zero", p)
	}
}
func TestIntervalsAndPercentile(t *testing.T) {
	t0 := time.Unix(0, 0)
	xs := []Interval{{t0, t0.Add(2 * time.Millisecond)}, {t0.Add(time.Millisecond), t0.Add(3 * time.Millisecond)}, {t0.Add(6 * time.Millisecond), t0.Add(8 * time.Millisecond)}}
	if ActiveMS(xs) != 5 {
		t.Fatal(ActiveMS(xs))
	}
	if *Percentile([]float64{0, 10}, .95) != 9.5 {
		t.Fatal("percentile_cont mismatch")
	}
}
