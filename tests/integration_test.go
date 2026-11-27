package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Qingbolan/SoCPool/internal/app"
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/httpapi"
	"github.com/Qingbolan/SoCPool/internal/mockserver"
	"github.com/Qingbolan/SoCPool/internal/postgres"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"github.com/Qingbolan/SoCPool/internal/reporting"
	"github.com/Qingbolan/SoCPool/internal/upstream"
	"github.com/jackc/pgx/v5"
)

type fixture struct {
	store      *postgres.Store
	cfg        *config.Config
	dispatcher *app.Dispatcher
	api        *httptest.Server
	mock       *httptest.Server
	ctx        context.Context
	cancel     context.CancelFunc
}

func TestSQLAggregationMatchesParallelFixtureAndWeekBoundaries(t *testing.T) {
	f := newFixture(t, false)
	gs, _ := f.store.Grants(f.ctx)
	start := time.Now().UTC().Truncate(time.Hour)
	end := start.Add(5 * time.Second)
	for i := 0; i < 4; i++ {
		r, _, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "sync", "fixture")
		if e != nil {
			t.Fatal(e)
		}
		r.AcceptedAt = start.Add(-time.Second)
		r.ReadyAt = r.AcceptedAt
		if _, _, e = f.store.Accept(f.ctx, r); e != nil {
			t.Fatal(e)
		}
		a := domain.Attempt{ID: domain.NewID(), RequestID: r.ID, TenantID: "a", Ordinal: 1, LeaseEpoch: 1, GrantID: gs[0].ID, OwnerID: "a", PolicyVersion: gs[0].Version, Domains: gs[0].Domains, IntentAt: start, State: domain.Sending, Quality: "complete", ProcessEpoch: "fixture"}
		if e = f.store.BeginSend(f.ctx, &r, a, 0); e != nil {
			t.Fatal(e)
		}
		a.StartAt = &start
		if e = f.store.MarkStart(f.ctx, a); e != nil {
			t.Fatal(e)
		}
		a.EndAt = &end
		a.DurationMS = domain.Ptr(5000.0)
		a.State = domain.Succeeded
		a.Usage = domain.Usage{Input: domain.Ptr(int64(10)), Output: domain.Ptr(int64(5)), Source: "provider"}
		old := r.Version
		r.Transition(domain.Succeeded, end)
		r.Timing.UpstreamLatencyMS = domain.Ptr(5000.0)
		if e = f.store.CommitOutcome(f.ctx, r, a, old, nil); e != nil {
			t.Fatal(e)
		}
	}
	filter := reporting.Filter{From: start.Add(-time.Minute), To: end.Add(time.Minute)}
	raw, e := f.store.Snapshot(f.ctx, "a", filter)
	if e != nil {
		t.Fatal(e)
	}
	_, sql, e := f.store.Aggregate(f.ctx, "a", filter, "upstream_latency_ms")
	if e != nil {
		t.Fatal(e)
	}
	memory := raw.Stats("upstream_latency_ms")
	for _, key := range []string{"counts", "latency", "parallelism", "usage"} {
		a, _ := json.Marshal(sql[key])
		b, _ := json.Marshal(memory[key])
		if !bytes.Equal(a, b) {
			t.Fatalf("%s SQL=%s memory=%s", key, a, b)
		}
	}
	_, week, e := f.store.Aggregate(f.ctx, "a", reporting.Filter{From: start, To: end.Add(time.Minute), AttemptWindow: true}, "upstream_latency_ms")
	if e != nil {
		t.Fatal(e)
	}
	counts := week["counts"].(map[string]int)
	if counts["logical_calls"] != 0 || counts["attempt_starts"] != 4 {
		t.Fatal("event week attribution incorrect", counts)
	}
}

func newFixture(t *testing.T, start bool) *fixture {
	t.Helper()
	if os.Getenv("SOCPOOL_INTEGRATION") != "1" {
		t.Skip("set SOCPOOL_INTEGRATION=1 with DATABASE_URL and fixture environment")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c, e := config.Load("../configs/mock.yaml")
	if e != nil {
		t.Fatal(e)
	}
	admin, e := pgx.Connect(ctx, c.DatabaseURL)
	if e != nil {
		t.Fatal(e)
	}
	name := "socpool_test_" + strings.ReplaceAll(domain.NewID(), "-", "")
	if _, e = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	cc, e := pgx.ParseConfig(c.DatabaseURL)
	if e != nil {
		t.Fatal(e)
	}
	cc.Database = name
	// ConnString retains the parsed original database, so reparse with a dedicated database parameter.
	c.DatabaseURL = cc.ConnString()
	if strings.HasPrefix(c.DatabaseURL, "postgres://") || strings.HasPrefix(c.DatabaseURL, "postgresql://") {
		sep := "?"
		if strings.Contains(c.DatabaseURL, "?") {
			sep = "&"
		}
		c.DatabaseURL += sep + "dbname=" + name
	} else {
		c.DatabaseURL += " dbname=" + name
	}
	mock := httptest.NewServer(mockserver.New(io.Discard).Handler())
	for i := range c.Grants {
		c.Grants[i].BaseURL = mock.URL
	}
	c.SMTP.Addr = ""
	s, e := postgres.Open(ctx, c)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	if e = s.Seed(ctx); e != nil {
		t.Fatal(e)
	}
	if e = s.AcquireLeader(ctx); e != nil {
		t.Fatal(e)
	}
	f := &fixture{store: s, cfg: c, mock: mock, ctx: ctx, cancel: cancel}
	if start {
		f.start(t)
	}
	t.Cleanup(func() {
		if f.api != nil {
			f.api.Close()
		}
		cancel()
		time.Sleep(50 * time.Millisecond)
		mock.Close()
		s.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	return f
}
func (f *fixture) start(t *testing.T) {
	if e := f.store.Recover(f.ctx); e != nil {
		t.Fatal(e)
	}
	domains, e := f.store.Domains(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	l := quota.New(domains)
	holds, e := f.store.RestoreLedger(f.ctx, l)
	if e != nil {
		t.Fatal(e)
	}
	exec := upstream.New(f.cfg)
	t.Cleanup(exec.Close)
	d := app.NewDispatcher(f.cfg, f.store, exec, l)
	for _, h := range holds {
		d.Hold(h)
	}
	if e = d.Start(f.ctx); e != nil {
		t.Fatal(e)
	}
	f.dispatcher = d
	api, e := httpapi.New(f.ctx, f.store, d, f.cfg, http.NotFoundHandler())
	if e != nil {
		t.Fatal(e)
	}
	f.api = httptest.NewServer(api.Handler())
}
func (f *fixture) call(t *testing.T, method, path, tenant string, body []byte, headers map[string]string) (int, http.Header, []byte) {
	t.Helper()
	r, e := http.NewRequest(method, f.api.URL+path, bytes.NewReader(body))
	if e != nil {
		t.Fatal(e)
	}
	r.Header.Set("Authorization", "Bearer "+os.Getenv("SOCPOOL_TOKEN_"+strings.ToUpper(tenant)))
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	res, e := http.DefaultClient.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	b, e := io.ReadAll(res.Body)
	if e != nil {
		t.Fatal(e)
	}
	return res.StatusCode, res.Header, b
}

var chat = []byte(`{"model":"mock-chat","messages":[{"role":"user","content":"private-test-prompt"}]}`)

func decode[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if e := json.Unmarshal(b, &v); e != nil {
		t.Fatal(e, string(b))
	}
	return v
}
func TestHTTPInferenceIdempotencyAndIsolation(t *testing.T) {
	f := newFixture(t, true)
	code, h, b := f.call(t, "POST", "/v1/chat/completions", "a", chat, map[string]string{"Idempotency-Key": "same-key"})
	if code != 200 {
		t.Fatal(code, string(b))
	}
	id := h.Get("X-Request-ID")
	for _, suffix := range []string{"", "/attempts"} {
		code, _, b = f.call(t, "GET", "/api/v1/requests/"+id+suffix, "b", nil, nil)
		if code != 404 {
			t.Fatal("tenant leak", code, string(b))
		}
	}
	code, _, b = f.call(t, "POST", "/v1/chat/completions", "a", chat, map[string]string{"Idempotency-Key": "same-key"})
	if code != 409 || !bytes.Contains(b, []byte("request_already_accepted")) {
		t.Fatal(code, string(b))
	}
	code, _, b = f.call(t, "POST", "/v1/chat/completions", "a", []byte(`{"model":"mock-chat","messages":[{"role":"user","content":"different"}]}`), map[string]string{"Idempotency-Key": "same-key"})
	if code != 409 {
		t.Fatal(code, string(b))
	}
	code, _, b = f.call(t, "POST", "/v1/chat/completions", "a", []byte(`{"model":"mock-chat","messages":[{"role":"user","content":"x"}],"stream":true}`), nil)
	if code != 200 || !bytes.Contains(b, []byte("[DONE]")) {
		t.Fatal(code, string(b))
	}
	var payloadCount int
	if e := f.store.Pool.QueryRow(f.ctx, "SELECT count(*) FROM payloads").Scan(&payloadCount); e != nil || payloadCount != 0 {
		t.Fatal("sync body persisted", payloadCount, e)
	}
}
func TestConcurrentAdmissionSingleObject(t *testing.T) {
	f := newFixture(t, false)
	gs, e := f.store.Grants(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	base, _, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{IdempotencyKey: "concurrent"}, gs, "sync", "p")
	if e != nil {
		t.Fatal(e)
	}
	ids := make(chan string, 12)
	errs := make(chan error, 12)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := base
			r.ID = domain.NewID()
			out, _, e := f.store.Accept(f.ctx, r)
			if e != nil {
				errs <- e
			}
			ids <- out.ID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	winner := ""
	for id := range ids {
		if winner == "" {
			winner = id
		}
		if id != winner {
			t.Fatal("duplicate logical objects")
		}
	}
	var n int
	f.store.Pool.QueryRow(f.ctx, "SELECT count(*) FROM requests").Scan(&n)
	if n != 1 {
		t.Fatal(n)
	}
}
func TestAtomicBatchAndCancellation(t *testing.T) {
	f := newFixture(t, true)
	line := fmt.Sprintf(`{"custom_id":"q1","endpoint":"/v1/chat/completions","body":%s}`+"\n", chat)
	code, _, b := f.call(t, "POST", "/api/v1/batches", "a", []byte(line+line), map[string]string{"Idempotency-Key": "invalid"})
	if code != 400 {
		t.Fatal(code, string(b))
	}
	var n int
	f.store.Pool.QueryRow(f.ctx, "SELECT count(*) FROM requests").Scan(&n)
	if n != 0 {
		t.Fatal("partial batch published")
	}
	var lines strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&lines, `{"custom_id":"q%d","endpoint":"/v1/chat/completions","body":%s}`+"\n", i, chat)
	}
	code, _, b = f.call(t, "POST", "/api/v1/batches", "a", []byte(lines.String()), map[string]string{"Idempotency-Key": "batch"})
	if code != 202 {
		t.Fatal(code, string(b))
	}
	batch := decode[struct {
		ID string `json:"id"`
	}](t, b)
	code, _, b = f.call(t, "POST", "/api/v1/batches/"+batch.ID+"/cancel", "a", nil, nil)
	if code != 202 {
		t.Fatal(code, string(b))
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		b, e := f.store.Batch(f.ctx, "a", batch.ID)
		if e != nil {
			t.Fatal(e)
		}
		if b.State == "cancelled" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("batch cancellation did not settle")
}
func TestCrashRecoveryDoesNotReplaySending(t *testing.T) {
	f := newFixture(t, false)
	gs, _ := f.store.Grants(f.ctx)
	r, body, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "batch", "old-process")
	if e != nil {
		t.Fatal(e)
	}
	batch := domain.Batch{ID: domain.NewID(), TenantID: "a", ExpiresAt: time.Now().Add(time.Hour)}
	r.BatchID = batch.ID
	r.CustomID = "q1"
	_, _, e = f.store.AcceptBatch(f.ctx, batch, "idem", "digest", []postgres.Input{{Request: r, Body: body}})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.store.Claim(f.ctx, &r); e != nil {
		t.Fatal(e)
	}
	a := domain.Attempt{ID: domain.NewID(), RequestID: r.ID, TenantID: "a", Ordinal: 1, LeaseEpoch: r.LeaseEpoch, GrantID: gs[0].ID, PolicyVersion: gs[0].Version, Domains: gs[0].Domains, IntentAt: time.Now(), State: domain.Sending, Quality: "complete"}
	if e = f.store.BeginSend(f.ctx, &r, a, 0); e != nil {
		t.Fatal(e)
	}
	if e = f.store.Recover(f.ctx); e != nil {
		t.Fatal(e)
	}
	actual, e := f.store.Request(f.ctx, "a", r.ID)
	if e != nil || actual.State != domain.Unknown {
		t.Fatal(actual, e)
	}
	pending, e := f.store.Pending(f.ctx)
	if e != nil || len(pending) != 0 {
		t.Fatal("unknown work requeued", pending, e)
	}
	old := r.Version
	r.Transition(domain.Succeeded, time.Now())
	a.EndAt = domain.Ptr(time.Now())
	if e = f.store.CommitOutcome(f.ctx, r, a, old, []byte(`{}`)); e == nil {
		t.Fatal("stale worker overwrote recovered unknown")
	}
	l := quota.New(f.cfg.Domains)
	holds, e := f.store.RestoreLedger(f.ctx, l)
	if e != nil || len(holds) != 2 {
		t.Fatal("uncertain inflight holds lost", holds, e)
	}
}
func TestLeaseBeforeSendRecoversAndResultsExpire(t *testing.T) {
	f := newFixture(t, false)
	gs, _ := f.store.Grants(f.ctx)
	r, body, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "batch", "old")
	if e != nil {
		t.Fatal(e)
	}
	b := domain.Batch{ID: domain.NewID(), TenantID: "a", ExpiresAt: time.Now().Add(time.Hour)}
	r.BatchID = b.ID
	r.CustomID = "q"
	if _, _, e = f.store.AcceptBatch(f.ctx, b, "idem", "digest", []postgres.Input{{Request: r, Body: body}}); e != nil {
		t.Fatal(e)
	}
	if e = f.store.Claim(f.ctx, &r); e != nil {
		t.Fatal(e)
	}
	f.start(t)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r, e = f.store.Request(f.ctx, "a", r.ID)
		if e != nil {
			t.Fatal(e)
		}
		if r.State == domain.Succeeded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r.State != domain.Succeeded || r.AttemptCount != 1 {
		t.Fatal(r)
	}
	if _, e = f.store.Pool.Exec(f.ctx, "UPDATE results SET expires_at=now()-interval '1 second' WHERE request_id=$1", r.ID); e != nil {
		t.Fatal(e)
	}
	code, _, raw := f.call(t, "GET", "/api/v1/batches/"+b.ID+"/results", "a", nil, nil)
	if code != 410 {
		t.Fatal(code, string(raw))
	}
}

func TestFrozenPolicyRejectsChangedQuotaWithoutAnAttempt(t *testing.T) {
	f := newFixture(t, false)
	hash, e := f.store.CapturePolicy(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	exp, e := f.store.CreateExperiment(f.ctx, "a", "frozen")
	if e != nil {
		t.Fatal(e)
	}
	run := domain.Run{ID: domain.NewID(), TenantID: "a", ExperimentID: exp.ID, PolicyHash: hash, Mode: "throughput", Manifest: json.RawMessage(`{}`), Status: "running", CreatedAt: time.Now()}
	if e = f.store.CreateRun(f.ctx, run, nil); e != nil {
		t.Fatal(e)
	}
	gs, _ := f.store.Grants(f.ctx)
	r, _, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "sync", "fixture")
	if e != nil {
		t.Fatal(e)
	}
	r.RunID = run.ID
	r.ExperimentID = exp.ID
	if _, _, e = f.store.Accept(f.ctx, r); e != nil {
		t.Fatal(e)
	}
	ds, _ := f.store.Domains(f.ctx)
	var changed quota.Domain
	for _, d := range ds {
		if d.ID == "mock-project" {
			changed = d
		}
	}
	changed.RPS = 8
	if e = f.store.UpdateDomain(f.ctx, "a", changed, changed.Version); e != nil {
		t.Fatal(e)
	}
	if e = f.store.UpdateDomain(f.ctx, "a", changed, changed.Version); e != domain.ErrConflict {
		t.Fatal("stale quota edit accepted", e)
	}
	a := domain.Attempt{ID: domain.NewID(), RequestID: r.ID, TenantID: "a", Ordinal: 1, LeaseEpoch: 1, GrantID: gs[0].ID, PolicyVersion: gs[0].Version, Domains: gs[0].Domains, IntentAt: time.Now(), State: domain.Sending}
	if e = f.store.BeginSend(f.ctx, &r, a, 0); e != domain.ErrPolicyChanged {
		t.Fatal("frozen run silently changed", e)
	}
	var count int
	f.store.Pool.QueryRow(f.ctx, "SELECT count(*) FROM attempts").Scan(&count)
	if count != 0 {
		t.Fatal("policy rejection wrote an attempt")
	}
}

func TestTenThousandItemAdmissionIsAtomicAndBounded(t *testing.T) {
	f := newFixture(t, false)
	f.cfg.Scheduler.MaxQueuedPerTenant = 10000
	var memoryBefore runtime.MemStats
	runtime.ReadMemStats(&memoryBefore)
	goroutinesBefore := runtime.NumGoroutine()
	gs, _ := f.store.Grants(f.ctx)
	batch := domain.Batch{ID: domain.NewID(), TenantID: "a", ExpiresAt: time.Now().Add(time.Hour)}
	inputs := make([]postgres.Input, 10000)
	for i := range inputs {
		r, body, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "batch", "fixture")
		if e != nil {
			t.Fatal(e)
		}
		r.BatchID = batch.ID
		r.CustomID = fmt.Sprint(i)
		inputs[i] = postgres.Input{Request: r, Body: body}
	}
	started := time.Now()
	if _, _, e := f.store.AcceptBatch(f.ctx, batch, "large", "digest", inputs); e != nil {
		t.Fatal(e)
	}
	var requests, payloads, outstanding int
	var size int64
	if e := f.store.Pool.QueryRow(f.ctx, "SELECT (SELECT count(*) FROM requests),(SELECT count(*) FROM payloads),(SELECT outstanding FROM capacity_counters WHERE scope='global'),(SELECT bytes FROM storage_counter WHERE id)").Scan(&requests, &payloads, &outstanding, &size); e != nil {
		t.Fatal(e)
	}
	if requests != 10000 || payloads != 10000 || outstanding != 10000 || size <= 0 {
		t.Fatal(requests, payloads, outstanding, size)
	}
	r, _, _ := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "sync", "fixture")
	if _, _, e := f.store.Accept(f.ctx, r); e != domain.ErrCapacity {
		t.Fatal("overload accepted", e)
	}
	var cipher []byte
	if e := f.store.Pool.QueryRow(f.ctx, "SELECT ciphertext FROM payloads LIMIT 1").Scan(&cipher); e != nil || bytes.Contains(cipher, []byte("2+2?")) {
		t.Fatal("plaintext stored", e)
	}
	var memoryAfter runtime.MemStats
	runtime.ReadMemStats(&memoryAfter)
	var idleTransactions int
	if e := f.store.Pool.QueryRow(f.ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND state='idle in transaction'").Scan(&idleTransactions); e != nil || idleTransactions != 0 {
		t.Fatal("transaction leak", idleTransactions, e)
	}
	t.Logf("admission allocation delta=%d bytes; heap=%d bytes; runtime_sys=%d bytes; goroutines=%d -> %d; execution_connections=%d; idle_transactions=%d", memoryAfter.TotalAlloc-memoryBefore.TotalAlloc, memoryAfter.HeapAlloc, memoryAfter.Sys, goroutinesBefore, runtime.NumGoroutine(), f.store.Pool.Stat().TotalConns(), idleTransactions)
	t.Logf("10,000 items atomically persisted in %v; encrypted storage=%d bytes", time.Since(started), size)
}

func TestReportRegenerationAndUnknownSMTPRecovery(t *testing.T) {
	f := newFixture(t, false)
	count, e := f.store.GenerateReports(f.ctx, time.Now(), true)
	if e != nil || count != 4 {
		t.Fatal(count, e)
	}
	count, e = f.store.GenerateReports(f.ctx, time.Now(), true)
	if e != nil || count != 0 {
		t.Fatal("duplicate report generated", count, e)
	}
	if _, e = f.store.Pool.Exec(f.ctx, "UPDATE mail_outbox SET state='sending'"); e != nil {
		t.Fatal(e)
	}
	if e = f.store.Recover(f.ctx); e != nil {
		t.Fatal(e)
	}
	var unknown int
	f.store.Pool.QueryRow(f.ctx, "SELECT count(*) FROM mail_outbox WHERE state='delivery_unknown'").Scan(&unknown)
	if unknown != 4 {
		t.Fatal(unknown)
	}
	loc, _ := time.LoadLocation("Asia/Singapore")
	start, end := postgres.Week(time.Date(2026, 12, 7, 9, 0, 0, 0, loc), loc)
	if start.Day() != 30 || start.Month() != time.November || end.Day() != 7 || end.Hour() != 0 {
		t.Fatal(start, end)
	}
}

func TestManagementPaginationQuotaCASAndPoolScope(t *testing.T) {
	f := newFixture(t, true)
	for i := 0; i < 3; i++ {
		if _, e := f.store.CreateExperiment(f.ctx, "a", fmt.Sprint(i)); e != nil {
			t.Fatal(e)
		}
	}
	code, _, raw := f.call(t, "GET", "/api/v1/experiments?limit=2", "a", nil, nil)
	if code != 200 {
		t.Fatal(code, string(raw))
	}
	page := decode[struct {
		Data []domain.Experiment `json:"data"`
		Next string              `json:"next_cursor"`
	}](t, raw)
	if len(page.Data) != 2 || page.Next == "" {
		t.Fatal(string(raw))
	}
	code, _, raw = f.call(t, "GET", "/api/v1/experiments?limit=2&cursor="+page.Next, "a", nil, nil)
	if code != 200 || len(decode[struct {
		Data []domain.Experiment `json:"data"`
	}](t, raw).Data) != 1 {
		t.Fatal(code, string(raw))
	}
	code, _, _ = f.call(t, "GET", "/api/v1/experiments?cursor="+page.Next, "b", nil, nil)
	if code != 400 {
		t.Fatal("cross tenant cursor", code)
	}
	code, _, _ = f.call(t, "GET", "/api/v1/usage?scope=pool", "b", nil, nil)
	if code != 403 {
		t.Fatal("member accessed pool stats", code)
	}
	code, _, raw = f.call(t, "GET", "/api/v1/usage?scope=pool", "a", nil, nil)
	if code != 200 {
		t.Fatal(code, string(raw))
	}
	code, _, raw = f.call(t, "PATCH", "/api/v1/quota-domains/mock-project", "a", []byte(`{"starts_per_second":8,"source":"verified-fixture"}`), map[string]string{"If-Match": "1"})
	if code != 200 {
		t.Fatal(code, string(raw))
	}
	code, _, _ = f.call(t, "PATCH", "/api/v1/quota-domains/mock-project", "a", []byte(`{"starts_per_second":16}`), map[string]string{"If-Match": "1"})
	if code != 409 || !f.dispatcher.Healthy() {
		t.Fatal("CAS conflict changed service health", code)
	}
	code, _, raw = f.call(t, "GET", "/metrics", "a", nil, nil)
	if code != 200 || !bytes.Contains(raw, []byte("socpool_database_write_seconds_count")) {
		t.Fatal(code, string(raw))
	}
}

func TestKnown429RetriesSameGrantAndUnknown429FreezesDomains(t *testing.T) {
	for _, known := range []bool{true, false} {
		t.Run(fmt.Sprint(known), func(t *testing.T) {
			f := newFixture(t, true)
			id := ""
			if known {
				id = "mock-project"
			}
			fixture, _ := json.Marshal(map[string]any{"header_delay": 20, "chunk_count": 1, "status": 429, "rate_domain": id, "retry_after": "1", "error_at": -1})
			req, _ := http.NewRequest("PUT", f.mock.URL+"/__control", bytes.NewReader(fixture))
			res, e := http.DefaultClient.Do(req)
			if e != nil {
				t.Fatal(e)
			}
			res.Body.Close()
			code, headers, body := f.call(t, "POST", "/v1/chat/completions", "a", chat, nil)
			if code != 429 {
				t.Fatal(code, string(body))
			}
			if headers.Get("Retry-After") != "1" || !bytes.Contains(body, []byte(`"code":"fixture_error"`)) || bytes.Contains(body, []byte("Synthetic failure")) {
				t.Fatalf("invalid error passthrough: %s", body)
			}
			rid := headers.Get("X-Request-ID")
			as, e := f.store.Attempts(f.ctx, "a", rid)
			if e != nil {
				t.Fatal(e)
			}
			if len(as) == 0 || string(as[0].ProviderCode) != `"fixture_error"` || as[0].RetryAfter != "1" {
				t.Fatal("missing provider error metadata")
			}
			expected := 1
			if known {
				expected = 2
			}
			if len(as) != expected {
				t.Fatal("unexpected retry count", len(as))
			}
			if known {
				if as[0].GrantID != as[1].GrantID || as[1].StartAt.Sub(*as[0].StartAt) < time.Second {
					t.Fatal("retry escaped its resource or cooldown", as)
				}
			} else {
				started := time.Now()
				status, h, resp := f.call(t, "POST", "/v1/chat/completions", "a", chat, nil)
				if status != 429 || !bytes.Contains(resp, []byte("quota_frozen")) || time.Since(started) > 2*time.Second || h.Get("Retry-After") != "" {
					t.Fatalf("blocked call should fail immediately: %d %s", status, resp)
				}
				if attempts, err := f.store.Attempts(f.ctx, "a", h.Get("X-Request-ID")); err != nil || len(attempts) != 0 {
					t.Fatal("local rejection reached upstream", err)
				}
				if status, _, _ := f.call(t, "GET", "/readyz", "a", nil, nil); status != 503 {
					t.Fatal("frozen gateway should not appear ready")
				}
				var frozen int
				if e = f.store.Pool.QueryRow(f.ctx, "SELECT count(*) FROM quota_domains WHERE frozen_reason='unclassified_quota'").Scan(&frozen); e != nil || frozen != 2 {
					t.Fatal("unknown limit did not conservatively freeze all applicable domains", frozen, e)
				}
			}
		})
	}
}

func TestRunFilteredLedgerAndExportStorageBudget(t *testing.T) {
	f := newFixture(t, true)
	exp, e := f.store.CreateExperiment(f.ctx, "a", "two runs")
	if e != nil {
		t.Fatal(e)
	}
	var runs []domain.Run
	for i := 0; i < 2; i++ {
		code, _, raw := f.call(t, "POST", "/api/v1/experiments/"+exp.ID+"/runs", "a", []byte(`{"mode":"throughput","manifest":{}}`), nil)
		if code != 201 {
			t.Fatal(code, string(raw))
		}
		run := decode[domain.Run](t, raw)
		runs = append(runs, run)
		code, _, raw = f.call(t, "POST", "/v1/chat/completions", "a", chat, map[string]string{"X-Run-ID": run.ID})
		if code != 200 {
			t.Fatal(code, string(raw))
		}
	}
	code, _, raw := f.call(t, "GET", "/api/v1/requests?run_id="+runs[0].ID, "a", nil, nil)
	if code != 200 {
		t.Fatal(code, string(raw))
	}
	page := decode[struct {
		Data []domain.Request `json:"data"`
	}](t, raw)
	if len(page.Data) != 1 || page.Data[0].RunID != runs[0].ID {
		t.Fatal("run filter leaked other run", string(raw))
	}
	code, _, _ = f.call(t, "GET", "/api/v1/requests?run_id="+runs[0].ID, "b", nil, nil)
	if code != 404 {
		t.Fatal("cross tenant run filter", code)
	}
	id := domain.NewID()
	if _, e = f.store.Pool.Exec(f.ctx, "INSERT INTO exports(id,tenant_id,experiment_id,state,expires_at) VALUES($1,'a',$2,'generating',now()+interval '1 hour')", id, exp.ID); e != nil {
		t.Fatal(e)
	}
	// A separate store configuration gives this export a tiny budget without racing the live dispatcher config.
	limited := *f.store
	cfg := *f.cfg
	cfg.Limits.StorageBytes = 10
	limited.Config = &cfg
	if e = limited.CompleteExport(f.ctx, "a", id, []byte("snapshot"), "checksum"); e != domain.ErrCapacity {
		t.Fatal("export exceeded storage budget", e)
	}
	var state string
	var content []byte
	f.store.Pool.QueryRow(f.ctx, "SELECT state,content FROM exports WHERE id=$1", id).Scan(&state, &content)
	if state != "generating" || len(content) != 0 {
		t.Fatal("rejected export partially published")
	}
}

func TestSerialTimingDictionaryThroughPersistedAttempts(t *testing.T) {
	f := newFixture(t, false)
	gs, _ := f.store.Grants(f.ctx)
	r, _, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "sync", "fixture")
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = f.store.Accept(f.ctx, r); e != nil {
		t.Fatal(e)
	}
	for i, ms := range []float64{300, 8900} {
		a := domain.Attempt{ID: domain.NewID(), RequestID: r.ID, TenantID: "a", Ordinal: i + 1, LeaseEpoch: r.LeaseEpoch + 1, GrantID: gs[0].ID, PolicyVersion: gs[0].Version, Domains: gs[0].Domains, IntentAt: time.Now(), State: domain.Sending, Quality: "complete", ProcessEpoch: "fixture"}
		if e = f.store.BeginSend(f.ctx, &r, a, 0); e != nil {
			t.Fatal(e)
		}
		a.StartAt = domain.Ptr(time.Now())
		if e = f.store.MarkStart(f.ctx, a); e != nil {
			t.Fatal(e)
		}
		a.DurationMS = &ms
		a.EndAt = domain.Ptr(a.StartAt.Add(time.Duration(ms) * time.Millisecond))
		old := r.Version
		if i == 0 {
			a.State = domain.Failed
			a.Status = 429
			r.Transition(domain.RetryWait, *a.EndAt)
		} else {
			a.State = domain.Succeeded
			r.Transition(domain.Succeeded, *a.EndAt)
		}
		if e = f.store.CommitOutcome(f.ctx, r, a, old, nil); e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			old = r.Version
			r.Transition(domain.Queued, time.Now())
			if e = f.store.Save(f.ctx, r, old); e != nil {
				t.Fatal(e)
			}
		}
	}
	old := r.Version
	r.Version++
	r.Timing.QueueMS = 2500
	r.Timing.RetryWaitMS = 700
	r.Timing.UpstreamTotalMS = domain.Ptr(9200.0)
	r.Timing.UpstreamLatencyMS = domain.Ptr(8900.0)
	if e = f.store.Save(f.ctx, r, old); e != nil {
		t.Fatal(e)
	}
	if e = f.store.Delivery(f.ctx, "a", r.ID, "complete", 12450); e != nil {
		t.Fatal(e)
	}
	r, e = f.store.Request(f.ctx, "a", r.ID)
	if e != nil || r.Timing.GatewayExclusiveMS == nil || *r.Timing.GatewayExclusiveMS != 50 || *r.Timing.EndToEndMS != 12450 {
		t.Fatal(r.Timing, e)
	}
	as, e := f.store.Attempts(f.ctx, "a", r.ID)
	if e != nil || len(as) != 2 || *as[0].DurationMS+*as[1].DurationMS != *r.Timing.UpstreamTotalMS {
		t.Fatal("attempt ledger cannot reconstruct total", as, e)
	}
}

func TestAdmissionUsesCurrentTokenContract(t *testing.T) {
	f := newFixture(t, true)
	code, _, raw := f.call(t, "PATCH", "/api/v1/quota-domains/mock-project", "a", []byte(`{"token_limit":100000,"source":"verified synthetic token bound"}`), map[string]string{"If-Match": "1"})
	if code != 200 {
		t.Fatal(code, string(raw))
	}
	code, _, raw = f.call(t, "POST", "/v1/chat/completions", "a", chat, nil)
	if code != 400 || !bytes.Contains(raw, []byte("reliable_token_upper_bound_required")) {
		t.Fatal("admission ignored live token contract", code, string(raw))
	}
	code, _, raw = f.call(t, "POST", "/v1/chat/completions", "a", []byte(`{"model":"mock-chat","messages":[{"role":"user","content":"2+2?"}],"max_tokens":32}`), nil)
	if code != 200 {
		t.Fatal(code, string(raw))
	}
	code, _, raw = f.call(t, "PATCH", "/api/v1/quota-domains/mock-project", "a", []byte(`{"token_limit":0}`), map[string]string{"If-Match": "2"})
	if code != 200 {
		t.Fatal(code, string(raw))
	}
	code, _, raw = f.call(t, "POST", "/v1/chat/completions", "a", chat, nil)
	if code != 200 {
		t.Fatal("disabled budget still required bound", code, string(raw))
	}
}

func TestOutcomeTakesAdmissionLockBeforeCapacityRow(t *testing.T) {
	f := newFixture(t, false)
	gs, _ := f.store.Grants(f.ctx)
	r, body, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "batch", "fixture")
	if e != nil {
		t.Fatal(e)
	}
	batch := domain.Batch{ID: domain.NewID(), TenantID: "a", ExpiresAt: time.Now().Add(time.Hour)}
	r.BatchID = batch.ID
	r.CustomID = "q1"
	if _, _, e = f.store.AcceptBatch(f.ctx, batch, "lock-order", "digest", []postgres.Input{{Request: r, Body: body}}); e != nil {
		t.Fatal(e)
	}
	a := domain.Attempt{ID: domain.NewID(), RequestID: r.ID, TenantID: "a", Ordinal: 1, LeaseEpoch: 1, GrantID: gs[0].ID, PolicyVersion: gs[0].Version, Domains: gs[0].Domains, IntentAt: time.Now(), State: domain.Sending, Quality: "complete"}
	if e = f.store.BeginSend(f.ctx, &r, a, 0); e != nil {
		t.Fatal(e)
	}
	a.StartAt = domain.Ptr(time.Now())
	if e = f.store.MarkStart(f.ctx, a); e != nil {
		t.Fatal(e)
	}
	a.EndAt = domain.Ptr(time.Now())
	a.DurationMS = domain.Ptr(1.0)
	a.State = domain.Succeeded
	old := r.Version
	r.Transition(domain.Succeeded, *a.EndAt)
	blocker, e := f.store.Pool.Begin(f.ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer blocker.Rollback(f.ctx)
	if _, e = blocker.Exec(f.ctx, "SELECT pg_advisory_xact_lock(8314702)"); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { done <- f.store.CommitOutcome(f.ctx, r, a, old, []byte(`{"result":"complete"}`)) }()
	deadline := time.Now().Add(2 * time.Second)
	waiting := 0
	for time.Now().Before(deadline) {
		if e = f.store.Pool.QueryRow(f.ctx, "SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND objid=8314702 AND NOT granted AND pid IN (SELECT pid FROM pg_stat_activity WHERE datname=current_database())").Scan(&waiting); e != nil {
			t.Fatal(e)
		}
		if waiting > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if waiting == 0 {
		t.Fatal("outcome did not reach capacity admission lock")
	}
	probe, cancel := context.WithTimeout(f.ctx, 500*time.Millisecond)
	defer cancel()
	// This is the row an accepting batch's COPY needs. The outcome waiting for
	// admission must not already hold it, or the two transactions form a cycle.
	if _, e = blocker.Exec(probe, "UPDATE capacity_counters SET outstanding=outstanding WHERE scope='global'"); e != nil {
		t.Fatal("outcome took a counter row before the admission lock", e)
	}
	if e = blocker.Rollback(f.ctx); e != nil {
		t.Fatal(e)
	}
	select {
	case e = <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("outcome remained blocked")
	}
}

func TestDashboardCountsEventsInTheirActualMinute(t *testing.T) {
	f := newFixture(t, false)
	gs, _ := f.store.Grants(f.ctx)
	start := time.Now().Add(-3 * time.Minute).Truncate(time.Minute)
	end := start.Add(70 * time.Second)
	r, _, e := app.Prepare(f.cfg, f.store.Vault, domain.Principal{TenantID: "a"}, "/v1/chat/completions", chat, app.Labels{}, gs, "sync", "fixture")
	if e != nil {
		t.Fatal(e)
	}
	r.AcceptedAt = start.Add(-time.Second)
	r.ReadyAt = r.AcceptedAt
	if _, _, e = f.store.Accept(f.ctx, r); e != nil {
		t.Fatal(e)
	}
	a := domain.Attempt{ID: domain.NewID(), RequestID: r.ID, TenantID: "a", Ordinal: 1, LeaseEpoch: 1, GrantID: gs[0].ID, PolicyVersion: gs[0].Version, Domains: gs[0].Domains, IntentAt: start, State: domain.Sending, Quality: "complete", ProcessEpoch: "fixture"}
	if e = f.store.BeginSend(f.ctx, &r, a, 0); e != nil {
		t.Fatal(e)
	}
	a.StartAt = &start
	if e = f.store.MarkStart(f.ctx, a); e != nil {
		t.Fatal(e)
	}
	a.EndAt = &end
	a.DurationMS = domain.Ptr(70000.0)
	a.State = domain.Succeeded
	old := r.Version
	r.Transition(domain.Succeeded, end)
	if e = f.store.CommitOutcome(f.ctx, r, a, old, nil); e != nil {
		t.Fatal(e)
	}
	snapshot, stats, e := f.store.Dashboard(f.ctx, "a", reporting.Filter{From: start, To: end.Add(time.Minute)})
	if e != nil {
		t.Fatal(e)
	}
	if stats["counts"].(map[string]int)["logical_calls"] != 0 || stats["counts"].(map[string]int)["attempt_starts"] != 1 {
		t.Fatal(stats)
	}
	if snapshot.Requests == nil || len(snapshot.Requests) != 0 {
		t.Fatal("dashboard must encode an empty request list as []")
	}
	first := snapshot.Buckets[start.UTC().Format(time.RFC3339)]
	second := snapshot.Buckets[end.Truncate(time.Minute).UTC().Format(time.RFC3339)]
	if first.Starts != 1 || first.Completed != 0 || second.Starts != 0 || second.Completed != 1 {
		t.Fatal("completion was placed into its start minute", snapshot.Buckets)
	}
	for _, tc := range []struct {
		tenant, model string
		want          int
	}{
		{"a", r.Model, 1}, {"a", "another-model", 0}, {"b", "", 0},
	} {
		got, measures, err := f.store.Dashboard(f.ctx, tc.tenant, reporting.Filter{From: start, To: end.Add(time.Minute), Model: tc.model})
		if err != nil {
			t.Fatal(err)
		}
		if measures["counts"].(map[string]int)["attempt_starts"] != tc.want || got.Buckets[start.UTC().Format(time.RFC3339)].Starts != tc.want || got.Buckets[end.Truncate(time.Minute).UTC().Format(time.RFC3339)].Completed != tc.want {
			t.Fatalf("incorrect dashboard scope: %+v", tc)
		}
	}
	if _, err := f.store.Request(f.ctx, "a", "invalid"); err != domain.ErrNotFound {
		t.Fatal(err)
	}
	if _, err := f.store.Request(f.ctx, "b", r.ID); err != domain.ErrNotFound {
		t.Fatal(err)
	}
	if got, err := f.store.Attempts(f.ctx, "b", r.ID); err != nil || len(got) != 0 {
		t.Fatal(err, got)
	}

}
