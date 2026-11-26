package httpapi

import (
	"net/http"
	"strings"
	"time"
)

func (s *Server) tokens(w http.ResponseWriter, r *http.Request) {
	tenant := principal(r).TenantID
	rows, e := s.store.Pool.Query(r.Context(), "SELECT id::text,prefix,expires_at,revoked_at,digest=$2 FROM tokens WHERE tenant_id=$1 ORDER BY id", tenant, s.credentials.gatewayDigests[tenant])
	if e != nil {
		dbError(w, e)
		return
	}
	defer rows.Close()
	data := []any{}
	for rows.Next() {
		var id, prefix string
		var original bool
		var expires, revoked *time.Time
		if e = rows.Scan(&id, &prefix, &expires, &revoked, &original); e != nil {
			dbError(w, e)
			return
		}
		data = append(data, map[string]any{"id": id, "prefix": prefix, "expires_at": expires, "revoked_at": revoked, "original": original})
	}
	writeJSON(w, 200, map[string]any{"data": data})
}
func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExpiresDays int `json:"expires_days"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	if in.ExpiresDays < 1 || in.ExpiresDays > 365 {
		fail(w, 400, "invalid_expiry", "expires_days must be 1–365", "")
		return
	}
	token := "sp_" + randomString()
	digest := s.store.Vault.Digest("token", []byte(token))
	expires := time.Now().Add(time.Duration(in.ExpiresDays) * 24 * time.Hour)
	var id string
	e := s.store.Pool.QueryRow(r.Context(), "INSERT INTO tokens(digest,tenant_id,prefix,expires_at) VALUES($1,$2,$3,$4) RETURNING id::text", digest, principal(r).TenantID, token[:11], expires).Scan(&id)
	if e != nil {
		dbError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"id": id, "token": token, "expires_at": expires, "display_once": true})
}
func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	tag, e := s.store.Pool.Exec(r.Context(), "UPDATE tokens SET revoked_at=COALESCE(revoked_at,now()) WHERE id::text=$1 AND tenant_id=$2", id, principal(r).TenantID)
	if e != nil {
		dbError(w, e)
		return
	}
	if tag.RowsAffected() != 1 {
		fail(w, 404, "not_found", "Token not found", "")
		return
	}
	w.WriteHeader(204)
}
func (s *Server) reportSubscription(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	_, e := s.store.Pool.Exec(r.Context(), "UPDATE tenants SET reports_enabled=$2 WHERE id=$1", principal(r).TenantID, in.Enabled)
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, map[string]any{"enabled": in.Enabled})
}
