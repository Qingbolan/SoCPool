package domain

import (
	"testing"
	"time"
)

func TestTerminalStatesCannotBeOverwritten(t *testing.T) {
	for _, s := range []State{Succeeded, Failed, Unknown, Partial, Cancelled, Expired, Interrupted} {
		r := Request{State: s, Version: 3}
		if r.Transition(Succeeded, time.Now()) == nil || r.Version != 3 {
			t.Fatalf("terminal %s was overwritten", s)
		}
	}
}
func TestLifecycle(t *testing.T) {
	r := Request{State: Queued}
	for _, s := range []State{Leased, Sending, RetryWait, Queued, Leased, Sending, Succeeded} {
		if e := r.Transition(s, time.Now()); e != nil {
			t.Fatal(e)
		}
	}
	if r.Version != 7 || r.FinishedAt == nil {
		t.Fatal(r)
	}
}
func TestGrantScopeAndIsolation(t *testing.T) {
	g := Grant{ID: "g", Status: "active", ExpiresAt: time.Now().Add(time.Hour), Members: []string{"a"}, Models: map[string][]string{"m": {"/chat"}}, Shared: true, OwnerID: "a"}
	r := Request{TenantID: "a", Model: "m", Endpoint: "/chat", Mode: "throughput"}
	if !g.Allows(r, time.Now()) {
		t.Fatal("valid route rejected")
	}
	r.Mode = "isolation"
	if g.Allows(r, time.Now()) {
		t.Fatal("shared route used for isolation")
	}
	r.Mode = "throughput"
	r.TenantID = "b"
	if g.Allows(r, time.Now()) {
		t.Fatal("unauthorized route accepted")
	}
}
