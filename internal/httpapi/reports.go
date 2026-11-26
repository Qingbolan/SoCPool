package httpapi

import (
	"net/http"
	"time"
)

func (s *Server) reports(w http.ResponseWriter, r *http.Request) { s.metadataList(w, r, "reports", "") }

func (s *Server) generateReports(w http.ResponseWriter, r *http.Request) {
	if !admin(w, r) {
		return
	}
	n, e := s.store.GenerateReports(r.Context(), time.Now(), true)
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 201, map[string]any{"generated": n})
}
