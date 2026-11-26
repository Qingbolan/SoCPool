package mail

import (
	"encoding/json"
	"fmt"
)

func Render(data []byte, console string) string {
	var v struct {
		Scope   string `json:"scope"`
		Version int    `json:"version"`
		Stats   struct {
			Counts  map[string]int `json:"counts"`
			Latency struct {
				P50      *float64 `json:"p50"`
				P95      *float64 `json:"p95"`
				Observed int      `json:"observed"`
				Missing  int      `json:"missing"`
			} `json:"latency"`
			Usage struct {
				Input          *int64 `json:"input_tokens"`
				Output         *int64 `json:"output_tokens"`
				InputObserved  int    `json:"input_observed"`
				OutputObserved int    `json:"output_observed"`
				Attempts       int    `json:"attempt_denominator"`
			} `json:"usage"`
		} `json:"stats"`
		Contribution struct {
			Consumption  int `json:"consumption"`
			Contribution int `json:"contribution"`
			Borrowed     int `json:"borrowed"`
			Lent         int `json:"lent"`
		} `json:"contribution"`
	}
	if json.Unmarshal(data, &v) != nil {
		return "Report unavailable. Open your console: " + console + "/#reports"
	}
	count := func(n *int64) string {
		if n == nil {
			return "not observed"
		}
		return fmt.Sprint(*n)
	}
	duration := func(n *float64) string {
		if n == nil {
			return "not observed"
		}
		return fmt.Sprintf("%.2f ms", *n)
	}
	return fmt.Sprintf("SoCPool weekly usage · %s · version %d\n\nCalls accepted: %d\nSuccessful calls: %d / %d accepted\nFailed: %d · Cancelled: %d · Partial: %d · Unknown: %d · Pending: %d\n\nConfirmed attempt starts: %d\nConsumed: %d · Contributed: %d\nBorrowed: %d · Lent: %d\n\nKnown input tokens: %s (%d / %d attempts observed)\nKnown output tokens: %s (%d / %d attempts observed)\nSuccessful upstream latency p50: %s · p95: %s\nLatency sample: %d observed · %d missing\n\nAttempt totals use the week of the start event. Logical calls use the week of acceptance. Missing values are not zero.\n\nYour console: %s/#reports\n", v.Scope, v.Version, v.Stats.Counts["logical_calls"], v.Stats.Counts["succeeded"], v.Stats.Counts["logical_calls"], v.Stats.Counts["failed"], v.Stats.Counts["cancelled"], v.Stats.Counts["partial"], v.Stats.Counts["unknown"], v.Stats.Counts["pending"], v.Stats.Counts["attempt_starts"], v.Contribution.Consumption, v.Contribution.Contribution, v.Contribution.Borrowed, v.Contribution.Lent, count(v.Stats.Usage.Input), v.Stats.Usage.InputObserved, v.Stats.Usage.Attempts, count(v.Stats.Usage.Output), v.Stats.Usage.OutputObserved, v.Stats.Usage.Attempts, duration(v.Stats.Latency.P50), duration(v.Stats.Latency.P95), v.Stats.Latency.Observed, v.Stats.Latency.Missing, console)
}
