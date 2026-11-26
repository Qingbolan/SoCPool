package app

import (
	"context"
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"github.com/Qingbolan/SoCPool/internal/upstream"
	"testing"
	"time"
)

type outcomeStore struct{ DispatchStore }

func (outcomeStore) CommitOutcome(context.Context, domain.Request, domain.Attempt, int64, []byte) error {
	return nil
}
func TestCompletionCannotReleaseAnotherRequestsHandoff(t *testing.T) {
	c := &config.Config{}
	c.Scheduler.MaxInflight = 2
	d := NewDispatcher(c, outcomeStore{}, nil, quota.New(nil))
	d.handoff = "new-request-awaiting-start"
	d.inflight = 2
	at := time.Now().Add(-time.Second)
	d.items["old"] = &pending{request: domain.Request{ID: "old", State: domain.Sending, Deadline: time.Now().Add(time.Hour), ReadyAt: at}, attempt: domain.Attempt{ID: "old-attempt", StartAt: &at}, cancel: func() {}}
	d.finish(context.Background(), completed{id: "old", out: upstream.Outcome{State: domain.Succeeded}, end: time.Now(), duration: 1000})
	if d.handoff != "new-request-awaiting-start" {
		t.Fatal("an unrelated completion released the serial start gate")
	}
	if d.inflight != 1 {
		t.Fatal("inflight slot not released exactly once")
	}
	d.finish(context.Background(), completed{id: "old", out: upstream.Outcome{State: domain.Succeeded}})
	if d.inflight != 1 {
		t.Fatal("duplicate completion released slot twice")
	}
}
func TestReconciliationCannotResurrectRetiredRequests(t *testing.T) {
	c := &config.Config{}
	c.Scheduler.MaxInflight = 1
	d := NewDispatcher(c, outcomeStore{}, nil, quota.New(nil))
	d.reconciling = true
	d.retired = map[string]bool{}
	r := domain.Request{ID: "cancelled-during-scan", Kind: "batch", TenantID: "a", State: domain.Queued}
	d.deliver(&pending{request: r}, upstream.Outcome{State: domain.Cancelled})
	d.handle(context.Background(), command{kind: "reconciled", requests: []domain.Request{r}})
	if len(d.items) != 0 || d.queue.Len() != 0 {
		t.Fatal("stale scan resurrected cancelled item")
	}
}

func TestSynchronousRestrictionsCheckEveryAuthorizedRoute(t *testing.T) {
	now := time.Now()
	l := quota.New([]quota.Domain{{ID: "pool"}, {ID: "a"}, {ID: "b"}})
	d := NewDispatcher(&config.Config{}, outcomeStore{}, nil, l)
	for _, id := range []string{"a", "b"} {
		d.grants = append(d.grants, domain.Grant{ID: id, Domains: []string{"pool", id}, Status: "active", ExpiresAt: now.Add(time.Hour), Members: []string{"a"}, Models: map[string][]string{"chat": {"/chat"}}})
	}
	req := domain.Request{TenantID: "a", Model: "chat", Endpoint: "/chat"}
	l.Freeze("a", "unclassified_quota")
	if code, _ := d.restriction(&req, now); code != "" {
		t.Fatal("healthy route blocked", code)
	}
	l.Cooldown("b", now.Add(2*time.Second))
	if code, until := d.restriction(&req, now); code != "quota_cooldown" || !until.Equal(now.Add(2*time.Second)) {
		t.Fatal(code, until)
	}
	if code, _ := d.restriction(&req, now.Add(2*time.Second)); code != "" {
		t.Fatal("cooldown did not expire")
	}
	l.Freeze("pool", "quota_restricted")
	if code, _ := d.restriction(&req, now); code != "quota_frozen" {
		t.Fatal(code)
	}
}

func TestEmbeddingLimitsCountAttemptsAcrossQuotaDomains(t *testing.T) {
	c := &config.Config{Embeddings: &config.EndpointPolicy{MaxInflight: 2, MaxPerGrant: 1}}
	c.Scheduler.MaxInflight = 4
	d := NewDispatcher(c, outcomeStore{}, nil, quota.New(nil))
	now := time.Now()
	a := domain.Grant{ID: "a", Status: "active", ExpiresAt: now.Add(time.Hour), Members: []string{"a"}, Models: map[string][]string{"embedding": {config.EmbeddingsPath}, "chat": {"/v1/chat/completions"}}}
	b := a
	b.ID = "b"
	embed := domain.Request{TenantID: "a", Model: "embedding", Endpoint: config.EmbeddingsPath}
	chat := domain.Request{TenantID: "a", Model: "chat", Endpoint: "/v1/chat/completions"}
	for _, id := range []string{"project", "account"} {
		d.Hold(quota.Hold{AttemptID: "one", Endpoint: embed.Endpoint, GrantID: a.ID, Domain: id, Until: now.Add(time.Second)})
	}
	if d.eligible(embed, a, now) || !d.eligible(embed, b, now) {
		t.Fatal("wrong per-account limit")
	}
	d.occupy("two", embed.Endpoint, b.ID)
	third := a
	third.ID = "c"
	if d.eligible(embed, third, now) || !d.eligible(chat, a, now) {
		t.Fatal("wrong pool limit or chat isolation")
	}
}
