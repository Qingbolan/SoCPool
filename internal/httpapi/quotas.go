package httpapi

import (
	"context"
	"encoding/json"
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) quotaDomains(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	ds, e := s.store.Domains(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"data": ds})
}
func (s *Server) patchQuota(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	version, e := strconv.ParseInt(strings.Trim(r.Header.Get("If-Match"), `"`), 10, 64)
	if e != nil || version < 1 {
		fail(w, 428, "if_match_required", "Current version is required in If-Match", "")
		return
	}
	ds, e := s.store.Domains(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	var existing *quota.Domain
	for _, d := range ds {
		if d.ID == r.PathValue("id") {
			v := d
			existing = &v
		}
	}
	if existing == nil {
		fail(w, 404, "not_found", "Quota domain not found", "")
		return
	}
	var patch map[string]json.RawMessage
	if !s.decode(w, r, &patch) {
		return
	}
	allowed := map[string]bool{"starts_per_second": true, "max_inflight": true, "window_starts": true, "token_limit": true, "source": true}
	for k := range patch {
		if !allowed[k] {
			fail(w, 400, "immutable_field", "Only rate, concurrency, window starts, token budget and source can change", "")
			return
		}
	}
	raw, _ := json.Marshal(existing)
	var merged map[string]json.RawMessage
	_ = json.Unmarshal(raw, &merged)
	for k, v := range patch {
		merged[k] = v
	}
	raw, _ = json.Marshal(merged)
	var d quota.Domain
	if json.Unmarshal(raw, &d) != nil || !d.ValidRate() || d.MaxInflight < 1 || d.WindowStarts < 0 || d.TokenLimit < 0 || strings.TrimSpace(d.Source) == "" {
		fail(w, 400, "invalid_domain", "Positive rate and concurrency and a quota source are required", "")
		return
	}
	if d.TokenLimit > 0 && s.config.Profile != "mock" {
		fail(w, 400, "token_bound_unverified", "Real token budgets require a verified tokenizer and output bound", "")
		return
	}
	if e = s.dispatcher.UpdateDomain(r.Context(), principal(r).TenantID, d, version); e != nil {
		dbError(w, e)
		return
	}
	d.Version = version + 1
	writeJSON(w, 200, d)
}

// admissionPolicy is an immutable view; administrative changes never mutate the
// bootstrap Config object that concurrent handlers and workers share.
func (s *Server) admissionPolicy(ctx context.Context) (*config.Config, []domain.Grant, error) {
	view := *s.config
	domains, e := s.store.Domains(ctx)
	if e != nil {
		return nil, nil, e
	}
	view.Domains = domains
	grants, e := s.store.Grants(ctx)
	return &view, grants, e
}
