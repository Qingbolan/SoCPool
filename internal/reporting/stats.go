package reporting

import (
	"github.com/Qingbolan/SoCPool/internal/domain"
	"math"
	"sort"
	"time"
)

type Filter struct {
	AttemptWindow bool      `json:"attempt_start_window,omitempty"`
	RunID         string    `json:"run_id,omitempty"`
	ExperimentID  string    `json:"experiment_id,omitempty"`
	Model         string    `json:"model,omitempty"`
	Method        string    `json:"method,omitempty"`
	Mode          string    `json:"mode,omitempty"`
	State         string    `json:"state,omitempty"`
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
}
type ActivityBucket struct {
	At        time.Time `json:"at"`
	Starts    int       `json:"starts"`
	Completed int       `json:"completed"`
}
type Snapshot struct {
	Buckets           map[string]ActivityBucket `json:"buckets,omitempty"`
	Contribution      map[string]any            `json:"contribution"`
	CompletedInWindow int                       `json:"completed_in_window"`
	ID                string                    `json:"snapshot_id"`
	AsOf              time.Time                 `json:"as_of"`
	Filter            Filter                    `json:"filter"`
	Requests          []domain.Request          `json:"requests"`
	Attempts          []domain.Attempt          `json:"attempts"`
	Runs              []domain.Run              `json:"runs"`
	PolicyHash        string                    `json:"policy_hash"`
}
type Interval struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func ActiveMS(xs []Interval) float64 {
	if len(xs) == 0 {
		return 0
	}
	ys := append([]Interval(nil), xs...)
	sort.Slice(ys, func(i, j int) bool { return ys[i].Start.Before(ys[j].Start) })
	start, end := ys[0].Start, ys[0].End
	var total float64
	for _, x := range ys[1:] {
		if x.Start.After(end) {
			total += domain.Millis(end.Sub(start))
			start, end = x.Start, x.End
		} else if x.End.After(end) {
			end = x.End
		}
	}
	return total + domain.Millis(end.Sub(start))
}
func Percentile(xs []float64, p float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	ys := append([]float64(nil), xs...)
	sort.Float64s(ys)
	rank := p * float64(len(ys)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	return domain.Ptr(ys[lo] + (ys[hi]-ys[lo])*(rank-float64(lo)))
}
func (s Snapshot) Stats(field string) map[string]any {
	counts := map[string]int{"logical_calls": len(s.Requests), "attempt_starts": 0, "uncertain_starts": 0, "succeeded": 0, "failed": 0, "unknown": 0, "partial": 0, "cancelled": 0, "expired": 0, "interrupted": 0, "pending": 0}
	latency := []float64{}
	missing := 0
	for _, r := range s.Requests {
		if r.State.Terminal() {
			counts[string(r.State)]++
		} else {
			counts["pending"]++
		}
		if r.State != domain.Succeeded {
			continue
		}
		var v *float64
		switch field {
		case "queue_time_ms":
			v = &r.Timing.QueueMS
		case "end_to_end_ms":
			v = r.Timing.EndToEndMS
		case "first_output_ms":
			v = r.Timing.FirstOutputMS
		default:
			v = r.Timing.UpstreamLatencyMS
		}
		if v == nil {
			missing++
		} else {
			latency = append(latency, *v)
		}
	}
	intervals := []Interval{}
	epochs := map[string]bool{}
	durationMissing := 0
	intervalMissing := 0
	var total float64
	var input, output int64
	inputN, outputN := 0, 0
	for _, a := range s.Attempts {
		if a.StartAt == nil {
			counts["uncertain_starts"]++
		} else {
			counts["attempt_starts"]++
		}
		if a.DurationMS == nil {
			durationMissing++
		} else {
			total += *a.DurationMS
		}
		if a.StartAt == nil || a.EndAt == nil || a.EndAt.Before(*a.StartAt) || a.Quality != "complete" {
			intervalMissing++
		} else {
			intervals = append(intervals, Interval{*a.StartAt, *a.EndAt})
			epochs[a.ProcessEpoch] = true
		}
		if a.Usage.Input != nil {
			input += *a.Usage.Input
			inputN++
		}
		if a.Usage.Output != nil {
			output += *a.Usage.Output
			outputN++
		}
	}

	m := Measurements{Counts: counts, LatencyObserved: len(latency), LatencyMissing: missing, Quantiles: [3]*float64{Percentile(latency, .5), Percentile(latency, .95), Percentile(latency, .99)}, DurationMissing: durationMissing, IntervalMissing: intervalMissing, TotalMS: total, ActiveMS: ActiveMS(intervals), ClockDomains: len(epochs), InputObserved: inputN, OutputObserved: outputN, Attempts: len(s.Attempts)}
	if inputN > 0 {
		m.InputTokens = &input
	}
	if outputN > 0 {
		m.OutputTokens = &output
	}
	return m.Result(s, field)
}

// Measurements is the common contract for in-memory fixture aggregation and SQL aggregation.
// Both paths preserve missing values and use identical denominators.
type Measurements struct {
	Counts                                         map[string]int
	LatencyObserved, LatencyMissing                int
	Quantiles                                      [3]*float64
	DurationMissing, IntervalMissing, ClockDomains int
	TotalMS, ActiveMS                              float64
	InputTokens, OutputTokens                      *int64
	InputObserved, OutputObserved, Attempts        int
}

func (m Measurements) Result(s Snapshot, field string) map[string]any {
	var cumulative, active, parallel, rate, wall *float64
	if m.DurationMissing == 0 {
		cumulative = &m.TotalMS
	}
	if m.IntervalMissing == 0 && m.ClockDomains <= 1 {
		active = &m.ActiveMS
	}
	if cumulative != nil && active != nil && *active > 0 {
		parallel = domain.Ptr(*cumulative / *active)
	}
	if n := m.Counts["logical_calls"]; n > 0 {
		rate = domain.Ptr(float64(m.Counts["succeeded"]) / float64(n))
	}
	if len(s.Runs) == 1 {
		wall = s.Runs[0].ClientWallMS
	}
	return map[string]any{"schema_version": 1, "snapshot_id": s.ID, "snapshot_version": s.ID, "as_of": s.AsOf, "filter": s.Filter, "run_id": s.Filter.RunID, "counts": m.Counts, "success_rate": rate, "success_rate_denominator": "accepted_logical_calls", "latency": map[string]any{"field": field, "population": "succeeded", "unit": "ms", "observed": m.LatencyObserved, "missing": m.LatencyMissing, "p50": m.Quantiles[0], "p95": m.Quantiles[1], "p99": m.Quantiles[2]}, "parallelism": map[string]any{"cumulative_api_ms": cumulative, "observed_sum_ms": m.TotalMS, "duration_missing_count": m.DurationMissing, "api_active_ms": active, "observed_active_ms": m.ActiveMS, "effective_parallelism": parallel, "intervals_missing": m.IntervalMissing, "clock_domains": m.ClockDomains}, "usage": map[string]any{"input_tokens": m.InputTokens, "output_tokens": m.OutputTokens, "input_observed": m.InputObserved, "output_observed": m.OutputObserved, "attempt_denominator": m.Attempts}, "client_wall_ms": wall, "critical_path_ms": nil, "critical_path_missing_reason": "dependency_graph_absent"}
}
