package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

type metadataCursor struct {
	Tenant, Kind, Parent, BeforeID string
	AsOf, Before                   time.Time
}

func (s *Server) metadataList(w http.ResponseWriter, r *http.Request, kind, parent string) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 1000 {
			fail(w, 400, "invalid_limit", "limit must be 1–1000", "")
			return
		}
		limit = n
	}
	now := time.Now()
	cursor := metadataCursor{Tenant: principal(r).TenantID, Kind: kind, Parent: parent, AsOf: now, Before: now, BeforeID: "~"}
	if encoded := r.URL.Query().Get("cursor"); encoded != "" {
		var c metadataCursor
		if s.store.Vault.Verify(encoded, &c) != nil || c.Tenant != cursor.Tenant || c.Kind != kind || c.Parent != parent || now.Sub(c.AsOf) > 24*time.Hour || c.AsOf.After(now) {
			fail(w, 400, "invalid_cursor", "Cursor does not belong to this listing or has expired", "")
			return
		}
		cursor = c
	}
	page, e := s.store.ListMetadata(r.Context(), cursor.Tenant, kind, parent, cursor.AsOf, cursor.Before, cursor.BeforeID, limit)
	if e != nil {
		dbError(w, e)
		return
	}
	if kind == "batches" {
		for i, raw := range page.Records {
			var v struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(raw, &v) != nil {
				fail(w, 503, "invalid_record", "Invalid stored metadata", "")
				return
			}
			b, e := s.store.Batch(r.Context(), cursor.Tenant, v.ID)
			if e != nil {
				dbError(w, e)
				return
			}
			page.Records[i], _ = json.Marshal(b)
		}
	}
	next := ""
	if page.More {
		cursor.Before = page.LastAt
		cursor.BeforeID = page.LastID
		next = s.store.Vault.Sign(cursor)
	}
	writeJSON(w, 200, map[string]any{"data": page.Records, "next_cursor": next, "as_of": cursor.AsOf, "schema_version": 1})
}
