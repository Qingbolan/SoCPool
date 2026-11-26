package httpapi

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/app"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/postgres"
	"net/http"
	"strconv"
	"time"
)

func (s *Server) submitBatch(w http.ResponseWriter, r *http.Request) {
	if !s.dispatcher.Healthy() {
		fail(w, 503, "not_ready", "Gateway is draining or unavailable", "")
		return
	}
	labels, ok := s.labels(w, r)
	if !ok {
		return
	}
	if labels.IdempotencyKey == "" {
		fail(w, 400, "idempotency_key_required", "Batch submissions require Idempotency-Key", "")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.config.Limits.BatchBytes)
	scan := bufio.NewScanner(r.Body)
	scan.Buffer(make([]byte, 4096), int(s.config.Limits.BodyBytes))
	policy, gs, e := s.admissionPolicy(r.Context())
	if e != nil {
		dbError(w, e)
		return
	}
	b := domain.Batch{ID: domain.NewID(), TenantID: principal(r).TenantID, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(24*time.Hour + s.config.Limits.Retention)}
	inputs := []postgres.Input{}
	seen := map[string]bool{}
	hash := sha256.New()
	line := 0
	for scan.Scan() {
		line++
		if line > s.config.Limits.BatchItems {
			fail(w, 413, "batch_item_limit", "Batch has too many items", "")
			return
		}
		var item struct {
			CustomID string          `json:"custom_id"`
			Endpoint string          `json:"endpoint"`
			Body     json.RawMessage `json:"body"`
		}
		if json.Unmarshal(scan.Bytes(), &item) != nil || item.CustomID == "" || len(item.CustomID) > 128 || seen[item.CustomID] {
			fail(w, 400, "invalid_batch_line", fmt.Sprintf("Invalid or duplicate custom_id at line %d", line), "")
			return
		}
		seen[item.CustomID] = true
		itemLabels := labels
		itemLabels.IdempotencyKey = ""
		req, body, e := app.Prepare(policy, s.store.Vault, principal(r), item.Endpoint, item.Body, itemLabels, gs, "batch", s.dispatcher.Epoch())
		if e != nil {
			fail(w, 400, "invalid_batch_line", fmt.Sprintf("Line %d: %s", line, e), "")
			return
		}
		req.BatchID = b.ID
		req.CustomID = item.CustomID
		req.TaskID = item.CustomID
		inputs = append(inputs, postgres.Input{Request: req, Body: body})
		canonical, _ := json.Marshal([]any{item.CustomID, item.Endpoint, req.BodyDigest})
		hash.Write(canonical)
		hash.Write([]byte{'\n'})
	}
	if scan.Err() != nil {
		fail(w, 413, "batch_input_limit", "Batch or line size exceeded, or upload interrupted", "")
		return
	}
	if len(inputs) == 0 {
		fail(w, 400, "empty_batch", "At least one item is required", "")
		return
	}
	id, duplicate, e := s.store.AcceptBatch(r.Context(), b, s.store.Vault.Digest(b.TenantID+":batch", []byte(labels.IdempotencyKey)), hex.EncodeToString(hash.Sum(nil)), inputs)
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 202, map[string]any{"id": id, "duplicate": duplicate, "status_url": "/api/v1/batches/" + id})
}
func (s *Server) batch(w http.ResponseWriter, r *http.Request) {
	b, e := s.store.Batch(r.Context(), principal(r).TenantID, r.PathValue("id"))
	if e != nil {
		dbError(w, e)
		return
	}
	writeJSON(w, 200, b)
}
func (s *Server) batches(w http.ResponseWriter, r *http.Request) { s.metadataList(w, r, "batches", "") }

type batchCursor struct {
	Tenant   string `json:"tenant"`
	Batch    string `json:"batch"`
	Snapshot string `json:"snapshot"`
	After    int    `json:"after"`
	Expires  int64  `json:"expires"`
}

func (s *Server) batchResults(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id := r.PathValue("id")
	b, e := s.store.Batch(r.Context(), p.TenantID, id)
	if e != nil {
		dbError(w, e)
		return
	}
	if time.Now().After(b.ExpiresAt) {
		fail(w, 410, "results_expired", "Result retention has elapsed", "")
		return
	}
	if b.State == "running" || b.State == "cancelling" {
		writeJSON(w, 202, map[string]any{"status": b.State, "message": "Results become immutable when all items settle"})
		return
	}
	cursor := batchCursor{Tenant: p.TenantID, Batch: id, Snapshot: id + ":" + b.State, After: -1, Expires: b.ExpiresAt.Unix()}
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		if s.store.Vault.Verify(raw, &cursor) != nil || cursor.Tenant != p.TenantID || cursor.Batch != id || cursor.Snapshot != id+":"+b.State || cursor.Expires < time.Now().Unix() {
			fail(w, 400, "invalid_cursor", "Cursor scope or snapshot mismatch", "")
			return
		}
	}
	limit := 100
	if x := r.URL.Query().Get("limit"); x != "" {
		n, e := strconv.Atoi(x)
		if e != nil || n < 1 || n > 1000 {
			fail(w, 400, "invalid_limit", "Limit must be 1–1000", "")
			return
		}
		limit = n
	}
	rows, e := s.store.Pool.Query(r.Context(), "SELECT i.ordinal,i.custom_id,r.data FROM batch_items i JOIN requests r ON r.id=i.request_id AND r.tenant_id=i.tenant_id WHERE i.tenant_id=$1 AND i.batch_id::text=$2 AND i.ordinal>$3 ORDER BY i.ordinal LIMIT $4", p.TenantID, id, cursor.After, limit)
	if e != nil {
		dbError(w, e)
		return
	}
	type item struct {
		Ordinal int
		ID      string
		Request domain.Request
	}
	items := []item{}
	for rows.Next() {
		var it item
		var raw []byte
		if e = rows.Scan(&it.Ordinal, &it.ID, &raw); e != nil {
			rows.Close()
			dbError(w, e)
			return
		}
		if e = json.Unmarshal(raw, &it.Request); e != nil {
			rows.Close()
			dbError(w, e)
			return
		}
		items = append(items, it)
	}
	rows.Close()
	data := []any{}
	for _, it := range items {
		entry := map[string]any{"custom_id": it.ID, "request_id": it.Request.ID, "state": it.Request.State, "error_code": it.Request.ErrorCode}
		body, e := s.store.Result(r.Context(), p.TenantID, it.Request.ID)
		if e == nil {
			entry["output"] = json.RawMessage(body)
		} else if it.Request.State == domain.Succeeded {
			fail(w, 410, "results_expired", "Result body is no longer retained", it.Request.ID)
			return
		}
		data = append(data, entry)
		cursor.After = it.Ordinal
	}
	next := ""
	if cursor.After < b.Total-1 {
		next = s.store.Vault.Sign(cursor)
	}
	writeJSON(w, 200, map[string]any{"data": data, "snapshot_id": cursor.Snapshot, "next_cursor": next})
}
func (s *Server) cancelBatch(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id := r.PathValue("id")
	if e := s.store.CancelBatchFlag(r.Context(), p.TenantID, id); e != nil {
		dbError(w, e)
		return
	}
	rs, e := s.store.RequestList(r.Context(), p.TenantID, "batch_id::text=$3 AND state IN ('queued','retry_wait','leased','sending')", []any{id}, s.config.Limits.BatchItems)
	if e != nil {
		dbError(w, e)
		return
	}
	for _, req := range rs {
		if e = s.dispatcher.Cancel(r.Context(), req.ID); e != nil {
			dbError(w, e)
			return
		}
	}
	writeJSON(w, 202, map[string]any{"id": id, "status": "cancelling"})
}
