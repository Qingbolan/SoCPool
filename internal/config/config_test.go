package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSoCLaaSListenerAndPublicURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres:///test")
	t.Setenv("SOCPOOL_ENCRYPTION_KEY", strings.Repeat("ab", 32))
	t.Setenv("SOCPOOL_HMAC_KEY", strings.Repeat("b", 64))
	template, err := os.ReadFile("../../configs/soclaas.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	for _, tc := range []struct {
		listen, publicURL string
		valid             bool
	}{
		{"127.0.0.1:8081", "http://127.0.0.1:8081", true},
		{"127.0.0.1:18081", "https://socpool.silan.tech", true},
		{"0.0.0.0:18081", "https://socpool.silan.tech", false},
		{"127.0.0.1:18081", "http://127.0.0.1:8081", false},
		{"127.0.0.1:18081", "http://socpool.silan.tech", false},
		{"127.0.0.1:18081", "https://user@example.org", false},
		{"127.0.0.1:18081", "https://example.org/api", false},
		{"127.0.0.1:18081", "https://example.org?test", false},
		{"127.0.0.1:18081", "https://", false},
	} {
		s := strings.Replace(string(template), "listen: 127.0.0.1:8081", "listen: "+tc.listen, 1)
		s = strings.Replace(s, "public_url: http://127.0.0.1:8081", "public_url: "+tc.publicURL, 1)
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); (err == nil) != tc.valid {
			t.Errorf("%s with %s: %v", tc.listen, tc.publicURL, err)
		}
	}
}
