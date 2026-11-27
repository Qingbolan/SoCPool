package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Qingbolan/SoCPool/internal/config"
)

func TestEmbeddingsTimeoutIsolationAndRecovery(t *testing.T) {
	f := newFixture(t, false)
	f.cfg.Scheduler.ConfirmedUpstreamMaxExecution = 0
	f.cfg.Scheduler.UnknownHold = time.Second
	f.cfg.Limits.IOTimeout = 100 * time.Millisecond
	f.cfg.Embeddings = &config.EndpointPolicy{MaxInflight: 1, MaxPerGrant: 1, IOTimeout: 400 * time.Millisecond, AttemptTimeout: time.Second, QueueTimeout: 3 * time.Second}
	f.start(t)
	delay := func(ms int) {
		t.Helper()
		req, err := http.NewRequest("PUT", f.mock.URL+"/__control", strings.NewReader(fmt.Sprintf(`{"header_delay":%d,"chunk_count":1,"status":200,"error_at":-1}`, ms)))
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode >= 300 {
			t.Fatal(res.StatusCode)
		}
	}
	embed := func(want int) string {
		t.Helper()
		code, h, b := f.call(t, "POST", config.EmbeddingsPath, "a", []byte(`{"model":"mock-embedding","input":["hi"]}`), nil)
		if code != want {
			t.Fatalf("%d: %s", code, b)
		}
		return h.Get("X-Request-ID")
	}
	delay(200)
	embed(200)
	delay(900)
	id := embed(504)
	var until time.Time
	var n int
	err := f.store.Pool.QueryRow(f.ctx, `SELECT min(v.hold_until),count(*) FROM reservations v JOIN attempts a ON a.id=v.attempt_id JOIN requests r ON r.id=a.request_id
 WHERE r.id=$1 AND r.state='unknown' AND NOT v.released AND abs(extract(epoch FROM v.hold_until-a.end_at)-1)<0.001`, id).Scan(&until, &n)
	if err != nil || n != 2 {
		t.Fatalf("hold across account and pool: %d %v", n, err)
	}
	delay(1)
	code, _, _ := f.call(t, "POST", "/v1/chat/completions", "a", chat, nil)
	if code != 200 || !time.Now().Before(until) {
		t.Fatalf("chat delayed by embedding hold: %d", code)
	}
	next := embed(200)
	var started time.Time
	if err = f.store.Pool.QueryRow(f.ctx, "SELECT start_at FROM attempts WHERE request_id=$1", next).Scan(&started); err != nil || started.Before(until) {
		t.Fatalf("incorrect slot reuse: %s / %s %v", started, until, err)
	}
	// Emulate the unbounded reservations left by an older deployment.
	if _, err = f.store.Pool.Exec(f.ctx, "UPDATE reservations SET released=false,hold_until='9999-12-31' WHERE attempt_id IN (SELECT id FROM attempts WHERE request_id=$1)", id); err != nil {
		t.Fatal(err)
	}
	if err = f.store.Recover(f.ctx); err != nil {
		t.Fatal(err)
	}
	err = f.store.Pool.QueryRow(f.ctx, `SELECT count(*) FROM reservations v JOIN attempts a ON a.id=v.attempt_id JOIN requests r ON r.id=a.request_id WHERE r.id=$1 AND r.state='unknown' AND v.released AND v.hold_until<=now()`, id).Scan(&n)
	if err != nil || n != 2 {
		t.Fatalf("recovered holds: %d %v", n, err)
	}
}
