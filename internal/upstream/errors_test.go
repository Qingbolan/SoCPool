package upstream

import (
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"net/http"
	"testing"
	"time"
)

func TestProviderQuotaSignals(t *testing.T) {
	now := time.Now()
	g := domain.Grant{BaseURL: config.SoCLaaSOrigin, Domains: []string{"soclaas", "soclaas-a"}}
	for _, tc := range []struct{ body, after, expected, code string }{
		{`{"error":{"code":"concurrency_limit_exceeded"}}`, "", "upstream_rate_limit", `"concurrency_limit_exceeded"`},
		{`{"error":{"code":1003,"message":"private"}}`, "10", "upstream_rate_limit", "1003"},
		{`{"error":{"type":"rate_limit_error","code":"api_key_ip_limit_exceeded"}}`, "", "quota_restricted", `"api_key_ip_limit_exceeded"`},
		{`{"error":{"code":"insufficient_quota"}}`, "20", "quota_restricted", `"insufficient_quota"`},
		{`{"error":{"code":"clsk_fake_secret"}}`, "", "unclassified_quota", ""},
		{`{"error":{"code":"bad line\nsecret"}}`, "bad", "unclassified_quota", ""},
		{`{"error":"unknown"}`, "", "unclassified_quota", ""},
	} {
		o := Outcome{Status: 429}
		o.httpFailure("soclaas", g, http.Header{"Retry-After": {tc.after}}, []byte(tc.body), "test-secret", now)
		if o.ErrorCode != tc.expected || string(o.ProviderCode) != tc.code {
			t.Fatalf("unexpected classification %+v", o)
		}
		if tc.expected == "upstream_rate_limit" {
			if o.Freeze || !o.SafeRetry || o.LimitDomain != "soclaas" || !o.RetryAt.After(now) {
				t.Fatal(o)
			}
		} else if !o.Freeze || o.SafeRetry {
			t.Fatal(o)
		}
	}
}
