package httpapi

import (
	"encoding/json"
	"github.com/Qingbolan/SoCPool/internal/app"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/upstream"
	"net/http/httptest"
	"testing"
	"time"
)

func TestInferenceFailureStatusAndCode(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 408, 413, 422, 429, 500, 502, 503, 504, 529} {
		w := httptest.NewRecorder()
		writeInferenceFailure(w, app.Result{Request: domain.Request{ID: "id", State: domain.Failed}, Outcome: upstream.Outcome{Status: status, ErrorCode: "upstream_http_error", ProviderCode: json.RawMessage("1234"), RetryAfter: "5"}})
		var body struct {
			Error struct {
				Code    int
				ID      string `json:"request_id"`
				Gateway string `json:"gateway_code"`
			}
		}
		if w.Code != status || w.Header().Get("Retry-After") != "5" || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Error.Code != 1234 || body.Error.ID != "id" || body.Error.Gateway != "upstream_http_error" {
			t.Fatal(status, w.Body.String())
		}
	}
	for code, status := range map[string]int{"upstream_timeout": 504, "upstream_transport_error": 502, "quota_frozen": 429, "quota_cooldown": 429, "route_unavailable": 503} {
		w := httptest.NewRecorder()
		writeInferenceFailure(w, app.Result{Outcome: upstream.Outcome{ErrorCode: code, RetryAt: time.Now().Add(3 * time.Second)}})
		if w.Code != status || (w.Header().Get("Retry-After") != "") != (code == "quota_cooldown") {
			t.Fatal(code, w.Code)
		}
	}
}
