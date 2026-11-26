package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Qingbolan/SoCPool/internal/app"
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/postgres"
	"github.com/Qingbolan/SoCPool/internal/reporting"
)

type principalKey struct{}
type Server struct {
	store       *postgres.Store
	dispatcher  *app.Dispatcher
	config      *config.Config
	root        context.Context
	waiters     atomic.Int64
	ui          http.Handler
	exports     chan struct{}
	oidc        *oidcLogin
	credentials *credentials
}

func New(ctx context.Context, s *postgres.Store, d *app.Dispatcher, c *config.Config, ui http.Handler) (*Server, error) {
	srv := &Server{store: s, dispatcher: d, config: c, root: ctx, ui: ui, exports: make(chan struct{}, 2)}
	access, err := newCredentials(s, c)
	if err != nil {
		return nil, err
	}
	srv.credentials = access
	if c.OIDC.Issuer != "" {
		var e error
		srv.oidc, e = newOIDC(ctx, c)
		if e != nil {
			return nil, e
		}
	}
	return srv, nil
}
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /livez", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "alive"}) })
	m.HandleFunc("GET /readyz", s.ready)
	m.HandleFunc("GET /auth/options", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]bool{"soclaas_key": s.config.Profile == "soclaas"})
	})
	m.HandleFunc("POST /auth/login", s.login)
	m.Handle("GET /auth/oidc", http.RedirectHandler("/", http.StatusSeeOther))
	m.HandleFunc("GET /auth/callback", s.oidcCallback)
	m.HandleFunc("POST /auth/logout", s.auth(s.logout))
	m.HandleFunc("GET /api/v1/tokens", s.auth(s.tokens))
	m.HandleFunc("POST /api/v1/tokens", s.auth(s.createToken))
	m.HandleFunc("DELETE /api/v1/tokens/{id}", s.auth(s.revokeToken))
	m.HandleFunc("PATCH /api/v1/reports/subscription", s.auth(s.reportSubscription))
	m.HandleFunc("GET /api/v1/me", s.auth(func(w http.ResponseWriter, r *http.Request) {
		p := principal(r)
		csrf := ""
		if c, e := r.Cookie("socpool_session"); e == nil {
			var v session
			if s.store.Vault.Verify(c.Value, &v) == nil {
				csrf = v.CSRF
			}
		}
		writeJSON(w, 200, map[string]any{"principal": p, "csrf": csrf, "profile": s.config.Profile, "policy_hash": s.config.Hash})
	}))
	for _, path := range []string{"/v1/chat/completions", "/v1/embeddings", "/v1/responses"} {
		m.HandleFunc("POST "+path, s.auth(s.infer))
	}
	m.HandleFunc("GET /v1/models", s.auth(s.models))
	m.HandleFunc("GET /api/v1/requests", s.auth(s.requests))
	m.HandleFunc("GET /api/v1/requests/{id}", s.auth(s.request))
	m.HandleFunc("GET /api/v1/requests/{id}/attempts", s.auth(s.attempts))
	m.HandleFunc("POST /api/v1/requests/{id}/cancel", s.auth(s.cancelRequest))
	m.HandleFunc("POST /api/v1/batches", s.auth(s.submitBatch))
	m.HandleFunc("GET /api/v1/batches", s.auth(s.batches))
	m.HandleFunc("GET /api/v1/batches/{id}", s.auth(s.batch))
	m.HandleFunc("GET /api/v1/batches/{id}/results", s.auth(s.batchResults))
	m.HandleFunc("POST /api/v1/batches/{id}/cancel", s.auth(s.cancelBatch))
	m.HandleFunc("POST /api/v1/experiments", s.auth(s.createExperiment))
	m.HandleFunc("GET /api/v1/experiments", s.auth(s.experiments))
	m.HandleFunc("POST /api/v1/experiments/{id}/runs", s.auth(s.createRun))
	m.HandleFunc("GET /api/v1/experiments/{id}/runs", s.auth(s.runs))
	m.HandleFunc("GET /api/v1/runs/{id}", s.auth(s.run))
	m.HandleFunc("POST /api/v1/runs/{id}/finish", s.auth(s.finishRun))
	m.HandleFunc("GET /api/v1/runs/{id}/stats", s.auth(s.stats))
	m.HandleFunc("GET /api/v1/experiments/{id}/stats", s.auth(s.stats))
	m.HandleFunc("GET /api/v1/models/stats", s.auth(s.stats))
	m.HandleFunc("GET /api/v1/runs/{id}/timeline", s.auth(s.timeline))
	m.HandleFunc("GET /api/v1/experiments/{id}/export", s.auth(s.export))
	m.HandleFunc("GET /api/v1/exports/{id}", s.auth(s.exportStatus))
	m.HandleFunc("GET /api/v1/exports/{id}/content", s.auth(s.exportContent))
	m.HandleFunc("GET /api/v1/usage", s.auth(s.usage))
	m.HandleFunc("GET /api/v1/pool/status", s.auth(s.pool))
	m.HandleFunc("GET /api/v1/dashboard", s.auth(s.dashboard))
	m.HandleFunc("GET /api/v1/events", s.auth(s.events))
	m.HandleFunc("GET /api/v1/reports", s.auth(s.reports))
	m.HandleFunc("POST /api/v1/reports/generate", s.auth(s.generateReports))
	m.HandleFunc("GET /api/v1/grants", s.auth(s.grants))
	m.HandleFunc("POST /api/v1/grants", s.auth(s.createGrant))
	m.HandleFunc("PATCH /api/v1/grants/{id}", s.auth(s.patchGrant))
	m.HandleFunc("POST /api/v1/grants/{id}/refresh", s.auth(s.refreshGrant))
	m.HandleFunc("GET /api/v1/audit", s.auth(s.audit))
	m.HandleFunc("POST /api/v1/attempts/{id}/reconcile", s.auth(s.reconcileAttempt))
	m.HandleFunc("GET /api/v1/quota-domains", s.auth(s.quotaDomains))
	m.HandleFunc("PATCH /api/v1/quota-domains/{id}", s.auth(s.patchQuota))
	m.HandleFunc("POST /api/v1/quota-domains/{id}/resume", s.auth(s.resumeDomain))
	m.HandleFunc("GET /metrics", s.auth(s.metrics))
	m.Handle("/", s.ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		m.ServeHTTP(w, r)
	})
}
func principal(r *http.Request) domain.Principal {
	return r.Context().Value(principalKey{}).(domain.Principal)
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code, message, id string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message, "request_id": id, "retryable": false}})
}
func dbError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, domain.ErrNotFound):
		fail(w, 404, "not_found", "Object not found", "")
	case errors.Is(e, domain.ErrConflict):
		fail(w, 409, "conflict", "Version or idempotency conflict", "")
	case errors.Is(e, domain.ErrCapacity):
		fail(w, 429, "queue_capacity", "Queue or storage capacity reached", "")
	default:
		fail(w, 503, "storage_unavailable", "Durable state is unavailable", "")
	}
}
func (s *Server) read(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	b, e := io.ReadAll(r.Body)
	if e != nil {
		var max *http.MaxBytesError
		if errors.As(e, &max) {
			fail(w, 413, "body_too_large", "Request exceeds configured size", "")
		} else {
			fail(w, 400, "invalid_body", "Could not read request", "")
		}
		return nil, false
	}
	return b, true
}
func (s *Server) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	b, ok := s.read(w, r, s.config.Limits.BodyBytes)
	if !ok {
		return false
	}
	if json.Unmarshal(b, v) != nil {
		fail(w, 400, "invalid_json", "Invalid JSON request", "")
		return false
	}
	return true
}
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if !s.dispatcher.Healthy() || s.store.Pool.Ping(ctx) != nil || s.waiters.Load() >= int64(s.config.Scheduler.MaxSyncWaiters) {
		fail(w, 503, "not_ready", "Gateway is not accepting work", "")
		return
	}
	if state := s.dispatcher.Status(); state["status"] == "paused" && state["reason"] == "quota_frozen" {
		fail(w, 503, "quota_frozen", "All upstream routes are suspended pending quota verification", "")
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ready", "policy_hash": s.config.Hash, "schema_version": postgres.SchemaVersion})
}

type session struct {
	Tenant  string `json:"tenant"`
	Expires int64  `json:"expires"`
	CSRF    string `json:"csrf"`
	Binding string `json:"binding"`
}

func randomString() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func (s *Server) setSession(w http.ResponseWriter, p domain.Principal, binding string) session {
	v := session{Tenant: p.TenantID, Expires: time.Now().Add(8 * time.Hour).Unix(), CSRF: randomString(), Binding: binding}
	http.SetCookie(w, &http.Cookie{Name: "socpool_session", Value: s.store.Vault.Sign(v), Path: "/", HttpOnly: true, Secure: s.config.Profile != "mock", SameSite: http.SameSiteStrictMode, MaxAge: 8 * 3600})
	return v
}
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p domain.Principal
		var e error
		if header := r.Header.Get("Authorization"); header != "" {
			scheme, bearer, ok := strings.Cut(header, " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") || bearer == "" {
				fail(w, 401, "invalid_token", "Expected a Bearer token", "")
				return
			}
			p, e = s.credentials.bearer(r.Context(), bearer, strings.HasPrefix(r.URL.Path, "/v1/"))
		} else {
			c, err := r.Cookie("socpool_session")
			if err != nil {
				fail(w, 401, "authentication_required", "Sign in or provide a gateway token", "")
				return
			}
			var v session
			if s.store.Vault.Verify(c.Value, &v) != nil || v.Expires <= time.Now().Unix() {
				fail(w, 401, "session_expired", "Session expired", "")
				return
			}
			if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-CSRF-Token") != v.CSRF {
				fail(w, 403, "csrf_required", "CSRF token mismatch", "")
				return
			}
			p, e = s.credentials.resolve(r.Context(), v.Tenant, v.Binding)
		}
		if e != nil {
			fail(w, 401, "invalid_token", "Token is invalid or revoked", "")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	}
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "socpool_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.config.Profile != "mock", SameSite: http.SameSiteStrictMode})
	w.WriteHeader(204)
}
func admin(w http.ResponseWriter, r *http.Request) bool {
	if principal(r).Role != "admin" {
		fail(w, 403, "admin_required", "Administrator role required", "")
		return false
	}
	return true
}
func (s *Server) filter(w http.ResponseWriter, r *http.Request) (reporting.Filter, bool) {
	now := time.Now().UTC()
	f := reporting.Filter{From: now.Add(-time.Hour), To: now, Model: r.URL.Query().Get("model"), Method: r.URL.Query().Get("method"), Mode: r.URL.Query().Get("mode"), State: r.URL.Query().Get("state")}
	f.RunID = r.URL.Query().Get("run_id")
	f.ExperimentID = r.URL.Query().Get("experiment_id")
	if strings.Contains(r.URL.Path, "/runs/") {
		f.RunID = r.PathValue("id")
	}
	if strings.Contains(r.URL.Path, "/experiments/") {
		f.ExperimentID = r.PathValue("id")
	}
	if f.RunID != "" {
		f.From = time.Unix(0, 0)
		run, e := s.store.Run(r.Context(), principal(r).TenantID, f.RunID)
		if e != nil {
			dbError(w, e)
			return f, false
		}
		if f.ExperimentID != "" && run.ExperimentID != f.ExperimentID {
			fail(w, 404, "not_found", "Run does not belong to this experiment", "")
			return f, false
		}
	}
	if f.ExperimentID != "" {
		f.From = time.Unix(0, 0)
		if e := s.store.ExperimentExists(r.Context(), principal(r).TenantID, f.ExperimentID); e != nil {
			dbError(w, e)
			return f, false
		}
	}
	for k, dst := range map[string]*time.Time{"from": &f.From, "to": &f.To} {
		if v := r.URL.Query().Get(k); v != "" {
			t, e := time.Parse(time.RFC3339Nano, v)
			if e != nil {
				fail(w, 400, "invalid_window", k+" must be RFC3339", "")
				return f, false
			}
			*dst = t
		}
	}
	if !f.From.Before(f.To) {
		fail(w, 400, "invalid_window", "from must precede to", "")
		return f, false
	}
	return f, true
}
