package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/app"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"net/http"
	"sync/atomic"
	"time"
)

func (s *Server) labels(w http.ResponseWriter, r *http.Request) (app.Labels, bool) {
	l := app.Labels{ExperimentID: r.Header.Get("X-Experiment-ID"), RunID: r.Header.Get("X-Run-ID"), TaskID: r.Header.Get("X-Task-ID"), MethodID: r.Header.Get("X-Method-ID"), Mode: r.Header.Get("X-SoCPool-Mode"), IdempotencyKey: r.Header.Get("Idempotency-Key")}
	p := principal(r)
	if l.RunID != "" {
		run, e := s.store.Run(r.Context(), p.TenantID, l.RunID)
		if e != nil {
			dbError(w, e)
			return l, false
		}
		if run.FinishedAt != nil {
			fail(w, 409, "run_finished", "Create a new run for new calls", "")
			return l, false
		}
		if l.ExperimentID != "" && l.ExperimentID != run.ExperimentID {
			fail(w, 400, "run_experiment_mismatch", "Run does not belong to experiment", "")
			return l, false
		}
		if l.Mode != "" && l.Mode != run.Mode {
			fail(w, 409, "run_mode_frozen", "Run mode cannot change", "")
			return l, false
		}
		l.ExperimentID = run.ExperimentID
		l.Mode = run.Mode
		if run.Mode == "benchmark" {
			var manifest struct {
				Methods map[string]json.RawMessage `json:"methods"`
			}
			_ = json.Unmarshal(run.Manifest, &manifest)
			if _, ok := manifest.Methods[l.MethodID]; !ok {
				fail(w, 400, "benchmark_method_required", "Choose a method frozen in the manifest", "")
				return l, false
			}
		}
	} else if l.Mode == "benchmark" {
		fail(w, 400, "benchmark_run_required", "Create a benchmark run first", "")
		return l, false
	}
	if l.ExperimentID != "" {
		if e := s.store.ExperimentExists(r.Context(), p.TenantID, l.ExperimentID); e != nil {
			dbError(w, e)
			return l, false
		}
	}
	return l, true
}
func (s *Server) infer(w http.ResponseWriter, r *http.Request) {
	received := time.Now()
	if !s.dispatcher.Healthy() {
		fail(w, 503, "scheduler_unavailable", "Scheduler unavailable", "")
		return
	}
	if s.waiters.Add(1) > int64(s.config.Scheduler.MaxSyncWaiters) {
		s.waiters.Add(-1)
		fail(w, 503, "sync_capacity", "Submit a durable batch or wait for capacity", "")
		return
	}
	defer s.waiters.Add(-1)
	labels, ok := s.labels(w, r)
	if !ok {
		return
	}
	body, ok := s.read(w, r, s.config.Limits.BodyBytes)
	if !ok {
		return
	}
	policy, grants, e := s.admissionPolicy(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	req, body, e := app.Prepare(policy, s.store.Vault, principal(r), r.URL.Path, body, labels, grants, "sync", s.dispatcher.Epoch())
	if e != nil {
		fail(w, 400, "invalid_request", e.Error(), "")
		return
	}
	req, duplicate, e := s.store.Accept(r.Context(), req)
	if e != nil {
		dbError(w, e)
		return
	}
	w.Header().Set("X-Request-ID", req.ID)
	w.Header().Set("Location", "/api/v1/requests/"+req.ID)
	if duplicate {
		fail(w, 409, "request_already_accepted", "Inspect the existing request; synchronous bodies are not retained", req.ID)
		return
	}
	sink := &httpSink{w: w, timeout: s.config.Limits.IOTimeout}
	done, e := s.dispatcher.Submit(s.root, req, body, sink)
	if e != nil {
		fail(w, 503, "dispatch_unavailable", "Request is recorded; inspect its status", req.ID)
		return
	}
	var result app.Result
	select {
	case result = <-done:
	case <-r.Context().Done():
		ctx, cancel := context.WithTimeout(s.root, 5*time.Second)
		_ = s.dispatcher.Cancel(ctx, req.ID)
		cancel()
		select {
		case <-done:
		case <-s.root.Done():
		}
		_ = s.store.Delivery(s.root, req.TenantID, req.ID, "disconnected", domain.Millis(time.Since(received)))
		return
	case <-s.root.Done():
		return
	}
	delivery := "complete"
	if !sink.opened.Load() {
		if result.Request.State == domain.Succeeded {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			if _, e = w.Write(result.Outcome.Body); e != nil {
				delivery = "failed"
			}
		} else {
			writeInferenceFailure(w, result)
			delivery = "error_delivered"
		}
	} else if result.Outcome.Delivery != "complete" {
		if result.Outcome.ErrorCode == "upstream_stream_error" {
			_, details := inferenceFailure(make(http.Header), result)
			frame, _ := json.Marshal(map[string]any{"error": details})
			if err := sink.Write([]byte("event: error\ndata: " + string(frame) + "\n\n")); err != nil {
				result.Outcome.Delivery = "failed"
			}
		}
		delivery = result.Outcome.Delivery
	}
	ctx, cancel := context.WithTimeout(s.root, 5*time.Second)
	defer cancel()
	_ = s.store.Delivery(ctx, req.TenantID, req.ID, delivery, domain.Millis(time.Since(received)))
}

type httpSink struct {
	w       http.ResponseWriter
	timeout time.Duration
	opened  atomic.Bool
}

func (s *httpSink) Open(status int, kind string) error {
	s.w.Header().Set("Content-Type", kind)
	s.w.Header().Set("Cache-Control", "no-cache")
	s.w.Header().Set("X-Accel-Buffering", "no")
	s.opened.Store(true)
	s.w.WriteHeader(status)
	return http.NewResponseController(s.w).Flush()
}
func (s *httpSink) Write(b []byte) error {
	rc := http.NewResponseController(s.w)
	if e := rc.SetWriteDeadline(time.Now().Add(s.timeout)); e != nil && e != http.ErrNotSupported {
		return e
	}
	if _, e := s.w.Write(b); e != nil {
		return e
	}
	return rc.Flush()
}
func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	gs, e := s.store.Grants(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	models := map[string]map[string]bool{}
	available := map[string]bool{}
	for _, g := range gs {
		member := false
		for _, id := range g.Members {
			if id == principal(r).TenantID {
				member = true
			}
		}
		if !member {
			continue
		}
		for model, eps := range g.Models {
			if models[model] == nil {
				models[model] = map[string]bool{}
			}
			for _, ep := range eps {
				models[model][ep] = true
			}
			available[model] = available[model] || (g.Status == "active" && g.ExpiresAt.After(time.Now()))
		}
	}
	data := []any{}
	for model, eps := range models {
		data = append(data, map[string]any{"id": model, "object": "model", "created": 0, "owned_by": "socpool", "capabilities": eps, "available": available[model], "responses_stateless_only": true})
	}
	writeJSON(w, 200, map[string]any{"object": "list", "data": data})
}
func (s *Server) request(w http.ResponseWriter, r *http.Request) {
	q, e := s.store.Request(r.Context(), principal(r).TenantID, r.PathValue("id"))
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, struct {
		SchemaVersion int `json:"schema_version"`
		domain.Request
		TTFTMissingReason string `json:"ttft_missing_reason"`
	}{1, q, "chunk_only"})
}
func (s *Server) attempts(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id := r.PathValue("id")
	if _, e := s.store.Request(r.Context(), p.TenantID, id); e != nil {
		dbError(w, e)
		return
	}
	as, e := s.store.Attempts(r.Context(), p.TenantID, id)
	if e != nil {
		dbError(w, e)
		return
	}
	if p.Role != "admin" {
		for i := range as {
			as[i].GrantID = ""
			as[i].OwnerID = ""
			as[i].Domains = nil
			as[i].GrantAlias = fmt.Sprintf("resource-%s", s.store.Vault.Digest(p.TenantID, []byte(as[i].GrantAlias))[:6])
		}
	}
	writeJSON(w, 200, map[string]any{"data": as})
}
func (s *Server) cancelRequest(w http.ResponseWriter, r *http.Request) {
	q, e := s.store.Request(r.Context(), principal(r).TenantID, r.PathValue("id"))
	if e != nil {
		dbError(w, e)
		return
	}
	if !q.State.Terminal() {
		e = s.dispatcher.Cancel(r.Context(), q.ID)
		if e != nil {
			dbError(w, e)
			return
		}
	}
	writeJSON(w, 202, map[string]any{"request_id": q.ID, "cancel_requested": true})
}
