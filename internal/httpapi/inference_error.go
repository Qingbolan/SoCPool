package httpapi

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/Qingbolan/SoCPool/internal/app"
	"github.com/Qingbolan/SoCPool/internal/domain"
)

// Only use a provider status when a real HTTP error was received. A local
// refusal has no upstream status, even when it also produces a 429.
func writeInferenceFailure(w http.ResponseWriter, result app.Result) {
	status, details := inferenceFailure(w.Header(), result)
	writeJSON(w, status, map[string]any{"error": details})
}
func inferenceFailure(header http.Header, result app.Result) (int, map[string]any) {
	out := result.Outcome
	status := http.StatusBadGateway
	message := "Upstream call did not complete"
	details := map[string]any{"code": out.ErrorCode, "request_id": result.Request.ID, "retryable": false}
	switch {
	case result.Request.State == domain.Cancelled:
		status = 499
		message = "Request cancelled"
	case result.Request.State == domain.Expired:
		status = http.StatusGatewayTimeout
		message = "Queue deadline exceeded"
	case out.ErrorCode == "quota_frozen":
		status = http.StatusTooManyRequests
		message = "All matching routes are paused pending quota verification"
	case out.ErrorCode == "quota_cooldown":
		status = http.StatusTooManyRequests
		message = "All matching routes are cooling down"
		details["retryable"] = true
		header.Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(time.Until(out.RetryAt).Seconds())))))
	case out.ErrorCode == "route_unavailable":
		status = http.StatusServiceUnavailable
		message = "No active route"
	case out.ErrorCode == "upstream_timeout":
		status = http.StatusGatewayTimeout
		message = "Timed out waiting for the upstream response"
	default:
		if out.Status >= 400 && out.Status <= 599 {
			status = out.Status
			message = "Upstream returned HTTP " + strconv.Itoa(status)
			if out.RetryAfter != "" {
				header.Set("Retry-After", out.RetryAfter)
			}
			details["retryable"] = out.SafeRetry && !out.Freeze
		}
		if out.Status != 0 {
			details["upstream_status"] = out.Status
		}
		if len(out.ProviderCode) > 0 {
			details["gateway_code"] = out.ErrorCode
			details["code"] = out.ProviderCode
		}
		if out.ProviderType != "" {
			details["type"] = out.ProviderType
		}
	}
	details["message"] = message
	return status, details
}
