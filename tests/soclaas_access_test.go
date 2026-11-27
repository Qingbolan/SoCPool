package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/httpapi"
)

// Grant membership allows borrowing, never authentication as another owner.
func TestSoCLaaSOwnerCredentials(t *testing.T) {
	f := newFixture(t, true)
	cfg := *f.cfg
	cfg.Profile = "soclaas"
	cfg.SecretEnv = map[string]string{"soclaas/a": "TEST_KEY_A", "soclaas/b": "TEST_KEY_B"}
	a, b := "test-a-"+domain.NewID(), "test-b-"+domain.NewID()
	t.Setenv("TEST_KEY_A", a)
	t.Setenv("TEST_KEY_B", b)
	password := os.Getenv("SOCPOOL_ACCESS_PASSWORD")
	start := func() *httptest.Server {
		srv, err := httpapi.New(f.ctx, f.store, f.dispatcher, &cfg, http.NotFoundHandler())
		if err != nil {
			t.Fatal(err)
		}
		h := httptest.NewTLSServer(srv.Handler())
		t.Cleanup(h.Close)
		return h
	}
	srv := start()
	jar, _ := cookiejar.New(nil)
	call := func(path, token string, body any, status int) map[string]any {
		t.Helper()
		method := "GET"
		var data []byte
		if body != nil {
			method = "POST"
			data, _ = json.Marshal(body)
		}
		req, err := http.NewRequest(method, srv.URL+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		client := srv.Client()
		client.Jar = jar
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("%s got %d want %d", path, resp.StatusCode, status)
		}
		raw, err := io.ReadAll(resp.Body)
		if err != nil || bytes.Contains(raw, []byte(b)) {
			t.Fatal("failed reading response or credential leaked")
		}
		var out map[string]any
		if err = json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	login := func(key, pass string, status int) map[string]any {
		return call("/auth/login", "", map[string]string{"token": key, "password": pass}, status)
	}
	login(b, password, 401)
	call("/v1/models", b, nil, 401)
	g := domain.Grant{ID: config.SoCLaaSGrant("b"), OwnerID: "b", Members: []string{"a", "b"}, SecretRef: config.SoCLaaSRef("b"), BaseURL: config.SoCLaaSOrigin, Status: "active", ExpiresAt: time.Now().Add(time.Hour), Shared: true, Share: 4, Domains: []string{"mock-project"}, Models: map[string][]string{"test": {"/v1/chat/completions"}}}
	save := func() {
		if err := f.store.UpdateGrant(f.ctx, "a", g, g.Version, g.Version == 0); err != nil {
			t.Fatal(err)
		}
		g.Version++
	}
	save()
	login(a, password, 401)
	login(b, "", 401)
	login(b, password+"x", 401)
	call("/v1/models", a, nil, 401)
	call("/v1/models", b, nil, 200)
	call("/api/v1/tokens", b, nil, 401)
	me := login(b, password, 200)
	if me["principal"].(map[string]any)["tenant_id"] != "b" {
		t.Fatal("login mapped to wrong tenant")
	}
	call("/api/v1/me", "", nil, 200)
	call("/api/v1/audit", "", nil, 403)
	call("/api/v1/requests", b, nil, 401)
	g.Status = "paused"
	save()
	call("/api/v1/me", "", nil, 401)
	call("/v1/models", b, nil, 401)
	login(b, password, 401)
	g.Status = "active"
	g.ExpiresAt = time.Now().Add(-time.Minute)
	save()
	call("/v1/models", b, nil, 401)
	g.ExpiresAt = time.Now().Add(time.Hour)
	save()
	login(b, password, 200)
	rotated := "test-new-" + domain.NewID()
	t.Setenv("TEST_KEY_B", rotated)
	srv = start()
	call("/api/v1/me", "", nil, 401)
	call("/v1/models", b, nil, 401)
	call("/v1/models", rotated, nil, 200)
	login(rotated, password, 200)
	t.Setenv("TEST_KEY_B", a)
	if _, err := httpapi.New(f.ctx, f.store, f.dispatcher, &cfg, http.NotFoundHandler()); err == nil {
		t.Fatal("duplicate owner keys accepted")
	}
}
