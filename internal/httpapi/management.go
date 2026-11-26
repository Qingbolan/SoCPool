package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/app"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/reporting"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	f, ok := s.filter(w, r)
	if !ok {
		return
	}
	tenant := principal(r).TenantID
	var snap reporting.Snapshot
	var stats map[string]any
	var e error
	if r.URL.Query().Get("scope") == "pool" {
		if !admin(w, r) {
			return
		}
		snap, stats, e = s.store.AggregatePool(r.Context(), f, "upstream_latency_ms")
	} else {
		snap, stats, e = s.store.Aggregate(r.Context(), tenant, f, "upstream_latency_ms")
	}
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"stats": stats, "contribution": snap.Contribution})
}
func (s *Server) pool(w http.ResponseWriter, r *http.Request) {
	v := map[string]any{}
	for k, x := range s.dispatcher.Status() {
		v[k] = x
	}
	if principal(r).Role != "admin" {
		delete(v, "quota_domains")
	}
	writeJSON(w, 200, v)
}
func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	f, ok := s.filter(w, r)
	if !ok {
		return
	}
	p := principal(r)
	snap, stats, e := s.store.Dashboard(r.Context(), p.TenantID, f)
	if e != nil {
		dbError(w, e)
		return
	}
	c := snap.Contribution
	pool := map[string]any{}
	for k, v := range s.dispatcher.Status() {
		pool[k] = v
	}
	if p.Role != "admin" {
		delete(pool, "quota_domains")
	}
	gs, e := s.publicGrants(r)
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"as_of": snap.AsOf, "snapshot_version": snap.ID, "stats": stats, "contribution": c, "pool": pool, "grants": gs, "requests": snap.Requests, "buckets": snap.Buckets, "timezone": s.config.Timezone})
}
func (s *Server) publicGrants(r *http.Request) ([]domain.Grant, error) {
	gs, e := s.store.Grants(r.Context())
	if e != nil {
		return nil, e
	}
	p := principal(r)
	out := []domain.Grant{}
	for _, g := range gs {
		g.SecretRef = ""
		if p.Role != "admin" {
			allowed := false
			for _, m := range g.Members {
				if m == p.TenantID {
					allowed = true
				}
			}
			if !allowed {
				continue
			}
			g.ID = "resource-" + s.store.Vault.Digest(p.TenantID, []byte(g.ID))[:6]
			g.Alias = g.ID
			g.OwnerID = ""
			g.Members = nil
			g.Domains = nil
			g.BaseURL = ""
			g.AuthorizationRef = ""
		}
		out = append(out, g)
	}
	return out, nil
}
func (s *Server) grants(w http.ResponseWriter, r *http.Request) {
	gs, e := s.publicGrants(r)
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"data": gs})
}
func (s *Server) createGrant(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	var g domain.Grant
	if !s.decode(w, r, &g) {
		return
	}
	if e := s.config.ValidateGrant(g); e != nil {
		fail(w, 400, "invalid_grant", e.Error(), "")
		return
	}
	if e := s.store.UpdateGrant(r.Context(), principal(r).TenantID, g, 0, true); e != nil {
		dbError(w, e)
		return
	}
	if e := s.dispatcher.Refresh(r.Context()); e != nil {
		dbError(w, e)
		return
	}
	g.SecretRef = ""
	g.Version = 1
	writeJSON(w, 201, g)
}
func (s *Server) patchGrant(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	version, e := strconv.ParseInt(strings.Trim(r.Header.Get("If-Match"), `"`), 10, 64)
	if e != nil {
		fail(w, 428, "if_match_required", "Current version is required in If-Match", "")
		return
	}
	gs, e := s.store.Grants(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	var existing *domain.Grant
	for _, g := range gs {
		if g.ID == r.PathValue("id") {
			copy := g
			existing = &copy
		}
	}
	if existing == nil {
		fail(w, 404, "not_found", "Grant not found", "")
		return
	}
	var patch map[string]json.RawMessage
	if !s.decode(w, r, &patch) {
		return
	}
	if _, ok := patch["id"]; ok {
		fail(w, 400, "immutable_field", "id cannot change", "")
		return
	}
	raw, _ := json.Marshal(existing)
	var merged map[string]json.RawMessage
	_ = json.Unmarshal(raw, &merged)
	for k, v := range patch {
		merged[k] = v
	}
	raw, _ = json.Marshal(merged)
	var g domain.Grant
	if json.Unmarshal(raw, &g) != nil {
		fail(w, 400, "invalid_grant", "Invalid grant fields", "")
		return
	}
	if e = s.config.ValidateGrant(g); e != nil {
		fail(w, 400, "invalid_grant", e.Error(), "")
		return
	}
	if e = s.store.UpdateGrant(r.Context(), principal(r).TenantID, g, version, false); e != nil {
		dbError(w, e)
		return
	}
	if e = s.dispatcher.Refresh(r.Context()); e != nil {
		dbError(w, e)
		return
	}
	g.Version = version + 1
	g.SecretRef = ""
	writeJSON(w, 200, g)
}
func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	rows, e := s.store.Reports.Query(r.Context(), "SELECT id,actor,action,object_id,created_at FROM audit_events ORDER BY id DESC LIMIT 100")
	if e != nil {
		dbError(w, e)
		return
	}
	defer rows.Close()
	data := []any{}
	for rows.Next() {
		var id int64
		var actor, action, object string
		var at time.Time
		if e = rows.Scan(&id, &actor, &action, &object, &at); e != nil {
			dbError(w, e)
			return
		}
		data = append(data, map[string]any{"id": id, "actor": actor, "action": action, "object_id": object, "at": at})
	}
	writeJSON(w, 200, map[string]any{"data": data})
}

func (s *Server) reconcileAttempt(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	var in struct {
		Evidence string        `json:"evidence"`
		Usage    *domain.Usage `json:"usage"`
		Release  bool          `json:"release_inflight"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	if len(strings.TrimSpace(in.Evidence)) < 8 || len(in.Evidence) > 1000 {
		fail(w, 400, "evidence_required", "Provide a redacted provider receipt or operator verification reference", "")
		return
	}
	if in.Usage != nil {
		for _, n := range []*int64{in.Usage.Input, in.Usage.Output, in.Usage.Cached} {
			if n != nil && *n < 0 {
				fail(w, 400, "invalid_usage", "Token counts cannot be negative", "")
				return
			}
		}
	}
	if e := s.store.Reconcile(r.Context(), principal(r).TenantID, r.PathValue("id"), in.Evidence, in.Usage, in.Release); e != nil {
		dbError(w, e)
		return
	}
	if in.Release {
		if e := s.dispatcher.ReleaseAttemptHold(r.Context(), r.PathValue("id")); e != nil {
			dbError(w, e)
			return
		}
	}
	writeJSON(w, 200, map[string]any{"attempt_id": r.PathValue("id"), "reconciled": true, "logical_outcome_unchanged": true})
}
func (s *Server) resumeDomain(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	id := r.PathValue("id")
	if e := s.dispatcher.ResumeDomain(r.Context(), id); e != nil {
		dbError(w, e)
		return
	}
	_, e := s.store.Pool.Exec(r.Context(), "INSERT INTO audit_events(actor,action,object_id,data) VALUES($1,'domain.resume',$2,'{}')", principal(r).TenantID, id)
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id, "status": "resumed"})
}
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	seq := int64(0)
	if h := r.Header.Get("Last-Event-ID"); h != "" {
		var e error
		seq, e = strconv.ParseInt(h, 10, 64)
		if e != nil || seq < 0 {
			fail(w, 400, "invalid_event_id", "Invalid Last-Event-ID", "")
			return
		}
	}
	p := principal(r)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(event string, id int64, payload string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(s.config.Limits.IOTimeout))
		_, e := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", id, event, payload)
		return e == nil && rc.Flush() == nil
	}
	var min, max int64
	if e := s.store.Pool.QueryRow(r.Context(), "SELECT COALESCE(min(seq),0),COALESCE(max(seq),0) FROM events WHERE tenant_id=$1", p.TenantID).Scan(&min, &max); e != nil {
		return
	}
	if seq == 0 || seq < min || seq > max {
		seq = max
		if !send("snapshot", seq, `{"refresh":true}`) {
			return
		}
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.root.Done():
			return
		case <-ticker.C:
			rows, e := s.store.Pool.Query(r.Context(), "SELECT seq,kind FROM events WHERE tenant_id=$1 AND seq>$2 ORDER BY seq LIMIT 1000", p.TenantID, seq)
			if e != nil {
				return
			}
			changed := false
			for rows.Next() {
				var kind string
				if rows.Scan(&seq, &kind) != nil {
					rows.Close()
					return
				}
				changed = true
			}
			rows.Close()
			event := "heartbeat"
			if changed {
				event = "change"
			}
			if !send(event, seq, `{"refresh":true}`) {
				return
			}
		}
	}
}
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	monitoring, e := s.store.Monitoring(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	v := s.dispatcher.Status()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	for key, metric := range map[string]string{"queued": "socpool_queue_depth", "inflight": "socpool_inflight", "worker_available": "socpool_worker_available", "scan_count": "socpool_scheduler_scans_total"} {
		if n, ok := v[key]; ok {
			fmt.Fprintf(w, "%s %v\n", metric, n)
		}
	}
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	fmt.Fprintf(w, "socpool_runtime_heap_bytes %d\nsocpool_runtime_sys_bytes %d\nsocpool_runtime_goroutines %d\n", memory.HeapAlloc, memory.Sys, runtime.NumGoroutine())
	fmt.Fprint(w, monitoring)
}

func (s *Server) refreshGrant(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	if s.waiters.Add(1) > int64(s.config.Scheduler.MaxSyncWaiters) {
		s.waiters.Add(-1)
		fail(w, 503, "sync_capacity", "Discovery waiter limit reached", "")
		return
	}
	defer s.waiters.Add(-1)
	gs, e := s.store.Grants(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	var grant *domain.Grant
	for _, g := range gs {
		if g.ID == r.PathValue("id") {
			copy := g
			grant = &copy
		}
	}
	if grant == nil {
		fail(w, 404, "not_found", "Grant not found", "")
		return
	}
	if grant.Status != "active" {
		fail(w, 409, "grant_inactive", "Activate an authorized resource before refreshing its capabilities", "")
		return
	}
	now := time.Now()
	q := domain.Request{ID: domain.NewID(), TenantID: "__system", Endpoint: "/v1/models", Model: "catalog", Kind: "system", Mode: "system", State: domain.Queued, Version: 1, AcceptedAt: now, ReadyAt: now, Deadline: now.Add(s.config.Scheduler.AttemptTimeout), PinnedGrant: grant.ID, ReservationTokens: 1, Quality: "complete", ProcessEpoch: s.dispatcher.Epoch(), BodyDigest: s.store.Vault.Digest("system", []byte(grant.ID))}
	q, _, e = s.store.Accept(r.Context(), q)
	if e != nil {
		dbError(w, e)
		return
	}
	done, e := s.dispatcher.Submit(s.root, q, nil, nil)
	if e != nil {
		dbError(w, e)
		return
	}
	var result app.Result
	select {
	case result = <-done:
	case <-r.Context().Done():
		ctx, cancel := context.WithTimeout(s.root, 5*time.Second)
		defer cancel()
		_ = s.dispatcher.Cancel(ctx, q.ID)
		return
	case <-s.root.Done():
		return
	}
	if result.Request.State != domain.Succeeded {
		fail(w, 502, "discovery_failed", "Inspect the system attempt ledger", q.ID)
		return
	}
	var catalog struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(result.Outcome.Body, &catalog) != nil {
		fail(w, 502, "invalid_catalog", "Provider returned an invalid catalog", q.ID)
		return
	}
	grant.CapabilityModels = []string{}
	for _, model := range catalog.Data {
		if len(model.ID) <= 256 {
			grant.CapabilityModels = append(grant.CapabilityModels, model.ID)
		}
	}
	grant.CapabilityAt = domain.Ptr(time.Now())
	if e = s.store.UpdateGrant(r.Context(), principal(r).TenantID, *grant, grant.Version, false); e != nil {
		dbError(w, e)
		return
	}
	if e = s.dispatcher.Refresh(r.Context()); e != nil {
		dbError(w, e)
		return
	}
	grant.SecretRef = ""
	grant.Version++
	writeJSON(w, 200, map[string]any{"grant": grant, "system_request_id": q.ID})
}
