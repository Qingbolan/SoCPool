package httpapi

import (
	"context"
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"net/http"
	"os"
	"time"
)

type oidcLogin struct {
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func newOIDC(ctx context.Context, c *config.Config) (*oidcLogin, error) {
	p, e := oidc.NewProvider(ctx, c.OIDC.Issuer)
	if e != nil {
		return nil, e
	}
	return &oidcLogin{config: oauth2.Config{ClientID: c.OIDC.ClientID, ClientSecret: os.Getenv(c.OIDC.ClientSecretEnv), Endpoint: p.Endpoint(), RedirectURL: c.PublicURL + "/auth/callback", Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}, verifier: p.Verifier(&oidc.Config{ClientID: c.OIDC.ClientID})}, nil
}

type oidcState struct {
	State    string
	Nonce    string
	Verifier string
	Expires  int64
	Tenant   string
	Binding  string
}

func (s *Server) oidcStart(w http.ResponseWriter, tenant, binding string) {
	v := oidcState{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier(), Expires: time.Now().Add(10 * time.Minute).Unix(), Tenant: tenant, Binding: binding}
	http.SetCookie(w, &http.Cookie{Name: "socpool_oidc", Value: s.store.Vault.Sign(v), Path: "/auth", MaxAge: 600, HttpOnly: true, Secure: s.config.Profile != "mock", SameSite: http.SameSiteLaxMode})
	url := s.oidc.config.AuthCodeURL(v.State, oidc.Nonce(v.Nonce), oauth2.S256ChallengeOption(v.Verifier))
	writeJSON(w, http.StatusOK, map[string]string{"redirect": url})
}
func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil {
		fail(w, 400, "oidc_unconfigured", "OIDC not configured", "")
		return
	}
	cookie, e := r.Cookie("socpool_oidc")
	var v oidcState
	if e != nil || s.store.Vault.Verify(cookie.Value, &v) != nil || v.Expires < time.Now().Unix() || v.State != r.URL.Query().Get("state") {
		fail(w, 400, "invalid_login_state", "Start login again", "")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "socpool_oidc", Path: "/auth", MaxAge: -1, HttpOnly: true, Secure: s.config.Profile != "mock", SameSite: http.SameSiteLaxMode})
	token, e := s.oidc.config.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(v.Verifier))
	if e != nil {
		fail(w, 401, "login_failed", "Identity provider exchange failed", "")
		return
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		fail(w, 401, "login_failed", "ID token missing", "")
		return
	}
	id, e := s.oidc.verifier.Verify(r.Context(), raw)
	if e != nil || id.Nonce != v.Nonce {
		fail(w, 401, "login_failed", "Identity verification failed", "")
		return
	}
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
	}
	if id.Claims(&claims) != nil || !claims.Verified {
		fail(w, 403, "verified_email_required", "Verified identity required", "")
		return
	}
	p, e := s.credentials.resolve(r.Context(), v.Tenant, v.Binding)
	if e != nil || p.Email == "" || p.Email != claims.Email {
		fail(w, 403, "membership_required", "Identity does not match this token", "")
		return
	}
	s.setSession(w, p, v.Binding)
	http.Redirect(w, r, "/", 303)
}
