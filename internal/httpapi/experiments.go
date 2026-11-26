package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"github.com/Qingbolan/SoCPool/internal/reporting"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) createExperiment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	if len(strings.TrimSpace(in.Name)) == 0 || len(in.Name) > 200 {
		fail(w, 400, "invalid_name", "Name must contain 1–200 characters", "")
		return
	}
	v, e := s.store.CreateExperiment(r.Context(), principal(r).TenantID, in.Name)
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 201, v)
}
func (s *Server) experiments(w http.ResponseWriter, r *http.Request) {
	s.metadataList(w, r, "experiments", "")
}

func (s *Server) createRun(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	exp := r.PathValue("id")
	if e := s.store.ExperimentExists(r.Context(), p.TenantID, exp); e != nil {
		dbError(w, e)
		return
	}
	var in struct {
		Mode     string                     `json:"mode"`
		Manifest map[string]json.RawMessage `json:"manifest"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	if in.Mode == "" {
		in.Mode = "throughput"
	}
	if in.Mode != "throughput" && in.Mode != "benchmark" && in.Mode != "isolation" {
		fail(w, 400, "invalid_mode", "Unsupported run mode", "")
		return
	}
	if in.Manifest == nil {
		in.Manifest = map[string]json.RawMessage{}
	}
	methods := map[string]quota.Domain{}
	if in.Mode == "benchmark" {
		for _, field := range []string{"program_commit", "dataset_hash", "model", "prompt_template_hash", "methods", "seed", "timeout_ms", "warmup_seconds", "measurement_seconds"} {
			if _, ok := in.Manifest[field]; !ok {
				fail(w, 400, "manifest_field_required", field, "")
				return
			}
		}
		if json.Unmarshal(in.Manifest["methods"], &methods) != nil || len(methods) == 0 {
			fail(w, 400, "invalid_methods", "Benchmark methods require starts_per_second and max_inflight", "")
			return
		}
		for name, d := range methods {
			if len(name) == 0 || len(name) > 128 || strings.ContainsAny(name, ": /\\") || d.RPS <= 0 || d.MaxInflight < 1 {
				fail(w, 400, "invalid_method_quota", name, "")
				return
			}
			d.Source = "frozen_run_manifest"
			methods[name] = d
		}
	}
	in.Manifest["gateway_policy_hash"], _ = json.Marshal(s.config.Hash)
	in.Manifest["gateway_cache"] = json.RawMessage("false")
	in.Manifest["model_revision_status"] = json.RawMessage(`"revision_unknown"`)
	in.Manifest["retry_attempts"], _ = json.Marshal(1)
	if in.Mode == "throughput" {
		in.Manifest["retry_attempts"], _ = json.Marshal(s.config.Scheduler.MaxAttempts)
	}
	policyHash, e := s.store.CapturePolicy(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	in.Manifest["policy_hash"], _ = json.Marshal(policyHash)
	manifest, _ := json.Marshal(in.Manifest)
	run := domain.Run{ID: domain.NewID(), TenantID: p.TenantID, ExperimentID: exp, Mode: in.Mode, Manifest: manifest, PolicyHash: policyHash, CreatedAt: time.Now(), Status: "running"}
	if e := s.store.CreateRun(r.Context(), run, methods); e != nil {
		dbError(w, e)
		return
	}
	if e := s.dispatcher.Refresh(r.Context()); e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 201, run)
}
func (s *Server) runs(w http.ResponseWriter, r *http.Request) {
	if e := s.store.ExperimentExists(r.Context(), principal(r).TenantID, r.PathValue("id")); e != nil {
		dbError(w, e)
		return
	}
	s.metadataList(w, r, "runs", r.PathValue("id"))
}
func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	v, e := s.store.Run(r.Context(), principal(r).TenantID, r.PathValue("id"))
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) finishRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WallMS  *float64 `json:"wall_ms"`
		Samples *int     `json:"samples"`
		Status  string   `json:"status"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	if in.WallMS == nil || math.IsNaN(*in.WallMS) || math.IsInf(*in.WallMS, 0) || *in.WallMS < 0 || in.Samples == nil || *in.Samples < 0 || (in.Status != "completed" && in.Status != "failed" && in.Status != "cancelled") {
		fail(w, 400, "invalid_run_result", "wall_ms, samples and terminal status are required", "")
		return
	}
	if e := s.store.FinishRun(r.Context(), principal(r).TenantID, r.PathValue("id"), *in.WallMS, *in.Samples, in.Status); e != nil {
		dbError(w, e)
		return
	}
	s.run(w, r)
}
func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	f, ok := s.filter(w, r)
	if !ok {
		return
	}
	field := r.URL.Query().Get("latency")
	if field == "" {
		field = "upstream_latency_ms"
	}
	if field != "upstream_latency_ms" && field != "queue_time_ms" && field != "first_output_ms" && field != "end_to_end_ms" {
		fail(w, 400, "invalid_latency", "Unsupported latency field", "")
		return
	}
	_, v, e := s.store.Aggregate(r.Context(), principal(r).TenantID, f, field)
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	f, ok := s.filter(w, r)
	if !ok {
		return
	}
	v, e := s.store.Snapshot(r.Context(), principal(r).TenantID, f)
	if e != nil {
		dbError(w, e)
		return
	}
	data := []any{}
	for _, a := range v.Attempts {
		data = append(data, map[string]any{"request_id": a.RequestID, "attempt_id": a.ID, "start_at": a.StartAt, "end_at": a.EndAt, "duration_ms": a.DurationMS, "quality": a.Quality, "process_epoch": a.ProcessEpoch})
	}
	writeJSON(w, 200, map[string]any{"data": data, "snapshot_id": v.ID, "as_of": v.AsOf})
}

type requestCursor struct {
	Tenant    string    `json:"tenant"`
	Filter    string    `json:"filter"`
	Before    time.Time `json:"before"`
	AfterTime time.Time `json:"after_time"`
	AfterID   string    `json:"after_id"`
	Expires   int64     `json:"expires"`
}

func (s *Server) requests(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	f, ok := s.filter(w, r)
	if !ok {
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 1000 {
			fail(w, 400, "invalid_limit", "Limit must be 1–1000", "")
			return
		}
		limit = n
	}
	filter := strings.Join([]string{f.RunID, f.ExperimentID, f.Model, f.Method, f.Mode, f.State, r.URL.Query().Get("from"), r.URL.Query().Get("to")}, "|")
	c := requestCursor{Tenant: p.TenantID, Filter: filter, Before: time.Now(), AfterTime: time.Unix(0, 0), AfterID: "00000000-0000-0000-0000-000000000000", Expires: time.Now().Add(time.Hour).Unix()}
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		if s.store.Vault.Verify(raw, &c) != nil || c.Tenant != p.TenantID || c.Filter != filter || c.Expires < time.Now().Unix() {
			fail(w, 400, "invalid_cursor", "Cursor scope mismatch", "")
			return
		}
		if r.URL.Query().Get("from") == "" && f.RunID == "" && f.ExperimentID == "" {
			f.From = c.Before.Add(-time.Hour)
		}
		if r.URL.Query().Get("to") == "" {
			f.To = c.Before
		}
	}
	rs, e := s.store.RequestList(r.Context(), p.TenantID, `created_at >= $3 AND created_at < $4 AND created_at <= $5 AND (created_at,id)>($6,$7::uuid) AND ($8='' OR model=$8) AND ($9='' OR data->>'method_id'=$9) AND ($10='' OR data->>'mode'=$10) AND ($11='' OR state=$11) AND ($12='' OR run_id::text=$12) AND ($13='' OR data->>'experiment_id'=$13)`, []any{f.From, f.To, c.Before, c.AfterTime, c.AfterID, f.Model, f.Method, f.Mode, f.State, f.RunID, f.ExperimentID}, limit+1)
	if e != nil {
		dbError(w, e)
		return
	}
	next := ""
	if len(rs) > limit {
		rs = rs[:limit]
		last := rs[len(rs)-1]
		c.AfterTime = last.AcceptedAt
		c.AfterID = last.ID
		next = s.store.Vault.Sign(c)
	}
	writeJSON(w, 200, map[string]any{"data": rs, "next_cursor": next, "as_of": c.Before, "consistency": "live_state_fixed_admission_window"})
}
func exportBytes(snap reporting.Snapshot, format string) ([]byte, string, error) {
	var records bytes.Buffer
	if format == "csv" {
		cw := csv.NewWriter(&records)
		_ = cw.Write([]string{"record_type", "id", "data_json"})
		for _, r := range snap.Requests {
			b, _ := json.Marshal(r)
			_ = cw.Write([]string{"request", r.ID, string(b)})
		}
		for _, a := range snap.Attempts {
			b, _ := json.Marshal(a)
			_ = cw.Write([]string{"attempt", a.ID, string(b)})
		}
		for _, r := range snap.Runs {
			b, _ := json.Marshal(r)
			_ = cw.Write([]string{"run", r.ID, string(b)})
		}
		cw.Flush()
		if e := cw.Error(); e != nil {
			return nil, "", e
		}
	} else {
		enc := json.NewEncoder(&records)
		for _, r := range snap.Requests {
			_ = enc.Encode(map[string]any{"record_type": "request", "data": r})
		}
		for _, a := range snap.Attempts {
			_ = enc.Encode(map[string]any{"record_type": "attempt", "data": a})
		}
		for _, r := range snap.Runs {
			_ = enc.Encode(map[string]any{"record_type": "run", "data": r})
		}
	}
	h := sha256.Sum256(records.Bytes())
	checksum := hex.EncodeToString(h[:])
	manifest := map[string]any{"record_type": "manifest", "schema_version": 1, "snapshot_id": snap.ID, "as_of": snap.AsOf, "filter": snap.Filter, "policy_hash": snap.PolicyHash, "rows": map[string]int{"requests": len(snap.Requests), "attempts": len(snap.Attempts), "runs": len(snap.Runs)}, "content_sha256": checksum, "checksum_scope": "bytes_after_manifest_newline"}
	if format == "csv" {
		return records.Bytes(), checksum, nil
	}
	m, _ := json.Marshal(manifest)
	return append(append(m, '\n'), records.Bytes()...), checksum, nil
}
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	f, ok := s.filter(w, r)
	if !ok {
		return
	}
	p := principal(r)
	format := r.URL.Query().Get("format")
	if format != "" && format != "jsonl" && format != "csv" {
		fail(w, 400, "invalid_format", "Choose jsonl or csv", "")
		return
	}
	snap, e := s.store.Snapshot(r.Context(), p.TenantID, f)
	if e != nil {
		dbError(w, e)
		return
	}
	s.redactSnapshot(p, &snap)
	if len(snap.Requests) > 1000 && format != "csv" {
		select {
		case s.exports <- struct{}{}:
		default:
			fail(w, 503, "export_capacity", "Two exports are already running", "")
			return
		}
		id := domain.NewID()
		_, e = s.store.Reports.Exec(r.Context(), "INSERT INTO exports(id,tenant_id,experiment_id,state,expires_at) VALUES($1,$2,$3,'generating',$4)", id, p.TenantID, f.ExperimentID, time.Now().Add(s.config.Limits.Retention))
		if e != nil {
			<-s.exports
			dbError(w, e)
			return
		}
		go func() {
			defer func() { <-s.exports }()
			ctx, cancel := context.WithTimeout(s.root, 2*time.Minute)
			defer cancel()
			b, sum, err := exportBytes(snap, "jsonl")
			if err != nil || int64(len(b)) > s.config.Limits.BatchBytes {
				_, _ = s.store.Reports.Exec(ctx, "UPDATE exports SET state='failed' WHERE id=$1", id)
				return
			}
			if err = s.store.CompleteExport(ctx, p.TenantID, id, b, sum); err != nil {
				_, _ = s.store.Reports.Exec(ctx, "UPDATE exports SET state='failed' WHERE id=$1 AND state='generating'", id)
			}
		}()
		writeJSON(w, 202, map[string]any{"export_id": id, "status_url": "/api/v1/exports/" + id})
		return
	}
	b, sum, e := exportBytes(snap, format)
	if e != nil {
		dbError(w, e)
		return
	}
	if int64(len(b)) > s.config.Limits.BatchBytes {
		fail(w, 413, "export_too_large", "Select a smaller time window", "")
		return
	}
	w.Header().Set("X-Content-SHA256", sum)
	w.Header().Set("X-Snapshot-ID", snap.ID)
	w.Header().Set("X-Export-As-Of", snap.AsOf.Format(time.RFC3339Nano))
	w.Header().Set("X-Policy-Hash", snap.PolicyHash)
	w.Header().Set("Content-Type", "application/x-ndjson")
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv")
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="socpool-%s.%s"`, snap.ID, map[bool]string{true: "csv", false: "jsonl"}[format == "csv"]))
	_, _ = w.Write(b)
}
func (s *Server) redactSnapshot(p domain.Principal, snap *reporting.Snapshot) {
	if p.Role == "admin" {
		return
	}
	for i := range snap.Attempts {
		a := &snap.Attempts[i]
		a.GrantAlias = "resource-" + s.store.Vault.Digest(p.TenantID, []byte(a.GrantID))[:6]
		a.GrantID = ""
		a.OwnerID = ""
		a.Domains = nil
	}
}
func (s *Server) exportStatus(w http.ResponseWriter, r *http.Request) {
	var state string
	var expires time.Time
	var checksum *string
	e := s.store.Reports.QueryRow(r.Context(), "SELECT state,expires_at,checksum FROM exports WHERE tenant_id=$1 AND id::text=$2", principal(r).TenantID, r.PathValue("id")).Scan(&state, &expires, &checksum)
	if e != nil {
		fail(w, 404, "not_found", "Export not found", "")
		return
	}
	if time.Now().After(expires) {
		fail(w, 410, "export_expired", "Export expired", "")
		return
	}
	writeJSON(w, 200, map[string]any{"id": r.PathValue("id"), "status": state, "expires_at": expires, "checksum": checksum})
}
func (s *Server) exportContent(w http.ResponseWriter, r *http.Request) {
	var state string
	var expires time.Time
	var b []byte
	e := s.store.Reports.QueryRow(r.Context(), "SELECT state,expires_at,content FROM exports WHERE tenant_id=$1 AND id::text=$2", principal(r).TenantID, r.PathValue("id")).Scan(&state, &expires, &b)
	if e != nil {
		fail(w, 404, "not_found", "Export not found", "")
		return
	}
	if time.Now().After(expires) {
		fail(w, 410, "export_expired", "Export expired", "")
		return
	}
	if state != "ready" {
		writeJSON(w, 202, map[string]string{"status": state})
		return
	}
	plain, e := s.store.Vault.Decrypt(principal(r).TenantID, b)
	if e != nil {
		dbError(w, e)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	_, _ = w.Write(plain)
}
