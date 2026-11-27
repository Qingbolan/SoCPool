package tests

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/Qingbolan/SoCPool/internal/httpapi"
)

func TestConsoleRequiresPasswordAndOriginalToken(t *testing.T) {
	f := newFixture(t, true)
	base := f.api.URL
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	do := func(method, path string, body any, csrf string, status int) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("%s status %d, want %d", path, resp.StatusCode, status)
		}
		var out map[string]any
		if status != 204 {
			if err = json.NewDecoder(resp.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	token, password := os.Getenv("SOCPOOL_TOKEN_B"), os.Getenv("SOCPOOL_ACCESS_PASSWORD")
	login := func(token, password string, status int) map[string]any {
		return do("POST", "/auth/login", map[string]string{"token": token, "password": password}, "", status)
	}
	login(token, "", 401)
	login("", password, 401)
	login(token, password+"wrong", 401)
	login(token+"wrong", password, 401)
	do("GET", "/api/v1/me", nil, "", 401)
	me := login(token, password, 200)
	if me["principal"].(map[string]any)["tenant_id"] != "b" {
		t.Fatal("wrong tenant")
	}
	csrf := me["csrf"].(string)
	do("GET", "/api/v1/audit", nil, "", 403)
	do("POST", "/api/v1/tokens", map[string]int{"expires_days": 1}, "", 403)
	issued := do("POST", "/api/v1/tokens", map[string]int{"expires_days": 1}, csrf, 201)
	do("POST", "/auth/logout", nil, csrf, 204)
	login(issued["token"].(string), password, 401)
	do("GET", "/api/v1/me", nil, "", 401)
	login(token, password, 200)
	do("GET", "/api/v1/me", nil, "", 200)
	rotated := password + "-rotated"
	t.Setenv("SOCPOOL_ACCESS_PASSWORD", rotated)
	srv, err := httpapi.New(f.ctx, f.store, f.dispatcher, f.cfg, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	restarted := httptest.NewServer(srv.Handler())
	defer restarted.Close()
	base = restarted.URL
	do("GET", "/api/v1/me", nil, "", 401)
	login(token, password, 401)
	login(token, rotated, 200)
	if _, err := f.store.Pool.Exec(f.ctx, "UPDATE tokens SET revoked_at=now() WHERE tenant_id='b'"); err != nil {
		t.Fatal(err)
	}
	do("GET", "/api/v1/me", nil, "", 401)
	login(token, rotated, 401)
}
