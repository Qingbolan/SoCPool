package httpapi

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
	"strings"

	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/postgres"
)

// Personal credentials are indexed only by keyed digests. A session is bound
// to the exact credential used at login, including its revocation policy.
type personalKey struct {
	tenant, digest, binding string
	upstream                bool
}

type credentials struct {
	store          *postgres.Store
	passwordDigest string
	byDigest       map[string]*personalKey
	byBinding      map[string]*personalKey
	gatewayDigests map[string]string
}

var errCredentials = errors.New("invalid credentials")

func newCredentials(store *postgres.Store, c *config.Config) (*credentials, error) {
	password := os.Getenv("SOCPOOL_ACCESS_PASSWORD")
	if strings.TrimSpace(password) == "" {
		return nil, errors.New("SOCPOOL_ACCESS_PASSWORD is required")
	}
	a := &credentials{
		store:          store,
		passwordDigest: store.Vault.Digest("console-password", []byte(password)),
		byDigest:       make(map[string]*personalKey),
		byBinding:      make(map[string]*personalKey),
		gatewayDigests: make(map[string]string),
	}
	add := func(tenant, raw string, upstream bool) error {
		digest := store.Vault.Digest("token", []byte(raw))
		if a.byDigest[digest] != nil || raw == password {
			return errors.New("each member key and the shared password must be distinct")
		}
		fields := []string{tenant, digest, a.passwordDigest, c.Profile, c.OIDC.Issuer, c.OIDC.ClientID}
		if upstream {
			fields = append(fields, "soclaas")
		} else {
			a.gatewayDigests[tenant] = digest
		}
		binding := store.Vault.Digest("console-session", []byte(strings.Join(fields, "\x00")))
		key := &personalKey{tenant: tenant, digest: digest, binding: binding, upstream: upstream}
		a.byDigest[digest] = key
		a.byBinding[binding] = key
		return nil
	}
	for _, t := range c.Tenants {
		if raw := os.Getenv(t.TokenEnv); raw != "" {
			if err := add(t.ID, raw, false); err != nil {
				return nil, err
			}
		}
		if c.Profile == "soclaas" {
			raw, err := c.Secret(config.SoCLaaSRef(t.ID))
			if err != nil {
				continue
			}
			if err = add(t.ID, raw, true); err != nil {
				return nil, err
			}
		}
	}
	if len(a.byDigest) == 0 {
		return nil, errors.New("no personal credentials configured")
	}
	return a, nil
}

func (a *credentials) resolve(ctx context.Context, tenant, binding string) (domain.Principal, error) {
	key := a.byBinding[binding]
	if key == nil || key.tenant != tenant {
		return domain.Principal{}, errCredentials
	}
	if key.upstream {
		return a.store.ActiveOwner(ctx, tenant)
	}
	p, err := a.store.AuthenticateDigest(ctx, key.digest)
	if err != nil || p.TenantID != tenant {
		return domain.Principal{}, errCredentials
	}
	return p, nil
}

func (a *credentials) authenticate(ctx context.Context, token, password string) (domain.Principal, string, error) {
	candidate := a.store.Vault.Digest("console-password", []byte(password))
	if !hmac.Equal([]byte(candidate), []byte(a.passwordDigest)) || token == "" {
		return domain.Principal{}, "", errCredentials
	}
	key := a.byDigest[a.store.Vault.Digest("token", []byte(token))]
	if key == nil {
		return domain.Principal{}, "", errCredentials
	}
	p, err := a.resolve(ctx, key.tenant, key.binding)
	return p, key.binding, err
}

func (a *credentials) bearer(ctx context.Context, raw string, inference bool) (domain.Principal, error) {
	digest := a.store.Vault.Digest("token", []byte(raw))
	if key := a.byDigest[digest]; key != nil && key.upstream {
		if !inference {
			return domain.Principal{}, errCredentials
		}
		return a.store.ActiveOwner(ctx, key.tenant)
	}
	return a.store.AuthenticateDigest(ctx, digest)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		fail(w, 415, "json_required", "Expected JSON", "")
		return
	}
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	b, ok := s.read(w, r, 8192)
	if !ok {
		return
	}
	if json.Unmarshal(b, &in) != nil {
		fail(w, 400, "invalid_json", "Invalid JSON request", "")
		return
	}
	p, binding, err := s.credentials.authenticate(r.Context(), in.Token, in.Password)
	if err != nil {
		fail(w, 401, "invalid_credentials", "Invalid token or access password", "")
		return
	}
	if s.oidc != nil {
		s.oidcStart(w, p.TenantID, binding)
		return
	}
	v := s.setSession(w, p, binding)
	writeJSON(w, 200, map[string]any{"principal": p, "csrf": v.CSRF, "profile": s.config.Profile, "policy_hash": s.config.Hash})
}
