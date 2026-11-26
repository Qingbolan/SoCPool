package upstream

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
)

// Keep machine identifiers only. Provider messages may include prompts or credentials.
var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)
var numericCode = regexp.MustCompile(`^-?[0-9]{1,15}$`)

func safeIdentifier(value, secret string) bool {
	s := strings.ToLower(value)
	return identifier.MatchString(value) && !strings.Contains(value, secret) &&
		!strings.Contains(s, "clsk_") && !strings.Contains(s, "sk-") && !strings.HasPrefix(s, "sp_")
}

func (o *Outcome) readError(body []byte, secret string) {
	var envelope struct {
		Error json.RawMessage `json:"error"`
		Code  json.RawMessage `json:"code"`
		Type  string          `json:"type"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return
	}
	if len(envelope.Error) > 0 {
		var inner struct {
			Code json.RawMessage `json:"code"`
			Type string          `json:"type"`
		}
		if json.Unmarshal(envelope.Error, &inner) == nil {
			if len(inner.Code) > 0 {
				envelope.Code = inner.Code
			}
			if inner.Type != "" {
				envelope.Type = inner.Type
			}
		}
	}
	if safeIdentifier(envelope.Type, secret) {
		o.ProviderType = envelope.Type
	}
	var name string
	if numericCode.Match(envelope.Code) || (json.Unmarshal(envelope.Code, &name) == nil && safeIdentifier(name, secret)) {
		o.ProviderCode = envelope.Code
	}
}

func (o *Outcome) httpFailure(profile string, g domain.Grant, headers http.Header, body []byte, secret string, now time.Time) {
	o.State = domain.Failed
	o.ErrorCode = "upstream_http_error"
	o.FailurePhase = "response_headers"
	o.readError(body, secret)
	if at, ok := RetryAfter(headers.Get("Retry-After"), now); ok && !at.Before(now) && !at.After(now.Add(366*24*time.Hour)) {
		o.RetryAt = at
		o.RetryAfter = headers.Get("Retry-After")
	}
	switch o.Status {
	case http.StatusUnauthorized:
		o.DisableGrant = true
		o.ErrorCode = "credential_rejected"
	case http.StatusForbidden:
		o.DisableGrant = true
		o.ErrorCode = "permission_denied"
	case http.StatusTooManyRequests:
		o.classifyLimit(profile, g, headers, now)
	}
}

func (o *Outcome) classifyLimit(profile string, g domain.Grant, h http.Header, now time.Time) {
	id, reason := h.Get("X-RateLimit-Domain"), h.Get("X-RateLimit-Reason")
	var code string
	_ = json.Unmarshal(o.ProviderCode, &code)
	code = strings.ToLower(code)
	// An access restriction can have type rate_limit_error. Never interpret that
	// type alone as permission to retry or rotate to another credential.
	for _, v := range []string{code, strings.ToLower(o.ProviderType), strings.ToLower(reason)} {
		if strings.Contains(v, "quota") || strings.Contains(v, "spend") || strings.Contains(v, "billing") || strings.Contains(v, "budget") || strings.Contains(v, "credit") || v == "ip_api_key_limit_exceeded" || v == "api_key_ip_limit_exceeded" {
			o.Freeze = true
			o.ErrorCode = "quota_restricted"
			return
		}
	}
	explicit := slices.Contains(g.Domains, id) && (reason == "rate" || reason == "concurrency")
	if !explicit && profile == "soclaas" && g.BaseURL == config.SoCLaaSOrigin && slices.Contains(g.Domains, "soclaas") {
		// SoCLaaS does not know our internal domain IDs. Back off the entire
		// project when it signals a temporary limit without a usable scope.
		switch code {
		case "rate_limit_exceeded", "requests_per_minute_exceeded", "concurrency_limit_exceeded", "too_many_requests", "concurrent_requests_exceeded", "rate_limit_reached":
			explicit = true
		default:
			explicit = o.RetryAfter != "" || reason == "rate" || reason == "concurrency"
		}
		id = "soclaas"
	}
	if !explicit {
		o.ErrorCode = "unclassified_quota"
		o.Freeze = true
		return
	}
	o.ErrorCode = "upstream_rate_limit"
	o.LimitDomain = id
	o.SafeRetry = true
	if !o.RetryAt.After(now) {
		o.RetryAt = now.Add(time.Second)
	}
}
