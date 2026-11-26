package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Embeddings    *EndpointPolicy `yaml:"embeddings"`
	Profile       string          `yaml:"profile"`
	Listen        string          `yaml:"listen"`
	Timezone      string          `yaml:"timezone"`
	PublicURL     string          `yaml:"public_url"`
	DatabaseURL   string          `yaml:"-"`
	EncryptionKey string          `yaml:"-"`
	HMACKey       string          `yaml:"-"`
	Hash          string          `yaml:"-"`
	Scheduler     struct {
		MaxInflight                   int           `yaml:"max_inflight"`
		MaxSyncWaiters                int           `yaml:"max_sync_waiters"`
		MaxQueuedGlobal               int           `yaml:"max_queued_global"`
		MaxQueuedPerTenant            int           `yaml:"max_queued_per_tenant"`
		QueueTimeout                  time.Duration `yaml:"queue_timeout_sync"`
		AttemptTimeout                time.Duration `yaml:"attempt_timeout"`
		UnknownHold                   time.Duration `yaml:"unknown_hold"`
		ConfirmedUpstreamMaxExecution time.Duration `yaml:"confirmed_upstream_max_execution"`
		MaxAttempts                   int           `yaml:"max_attempts"`
		RetryPerMinute                int           `yaml:"retry_per_minute"`
	} `yaml:"scheduler"`
	Limits struct {
		BodyBytes     int64         `yaml:"body_bytes"`
		ResponseBytes int64         `yaml:"response_bytes"`
		SSEEventBytes int           `yaml:"sse_event_bytes"`
		BatchBytes    int64         `yaml:"batch_bytes"`
		BatchItems    int           `yaml:"batch_items"`
		StorageBytes  int64         `yaml:"storage_bytes"`
		IOTimeout     time.Duration `yaml:"io_timeout"`
		Retention     time.Duration `yaml:"result_retention"`
		MetadataDays  int           `yaml:"metadata_days"`
	} `yaml:"limits"`
	Domains   []quota.Domain    `yaml:"quota_domains"`
	Grants    []domain.Grant    `yaml:"grants"`
	SecretEnv map[string]string `yaml:"secret_env"`
	Tenants   []struct {
		ID       string `yaml:"id"`
		Name     string `yaml:"name"`
		Role     string `yaml:"role"`
		Email    string `yaml:"email"`
		TokenEnv string `yaml:"token_env"`
	} `yaml:"tenants"`
	SMTP struct {
		Addr        string `yaml:"addr"`
		From        string `yaml:"from"`
		Username    string `yaml:"username"`
		PasswordEnv string `yaml:"password_env"`
	} `yaml:"smtp"`
	OIDC struct {
		Issuer          string `yaml:"issuer"`
		ClientID        string `yaml:"client_id"`
		ClientSecretEnv string `yaml:"client_secret_env"`
	} `yaml:"oidc"`
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err = yaml.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	c.DatabaseURL = os.Getenv("DATABASE_URL")
	c.EncryptionKey = os.Getenv("SOCPOOL_ENCRYPTION_KEY")
	c.HMACKey = os.Getenv("SOCPOOL_HMAC_KEY")
	h := sha256.Sum256(b)
	c.Hash = hex.EncodeToString(h[:])
	if c.Profile == "soclaas" {
		host, _, err := net.SplitHostPort(c.Listen)
		if err != nil || host != "127.0.0.1" || (c.PublicURL != "http://"+c.Listen && !httpsOrigin(c.PublicURL)) {
			return nil, fmt.Errorf("SoCLaaS requires loopback listen and a matching local URL or HTTPS origin")
		}
	} else if c.Profile != "mock" && c.Profile != "production" {
		return nil, fmt.Errorf("profile must be mock, soclaas or production")
	}
	if c.DatabaseURL == "" || len(c.EncryptionKey) != 64 || len(c.HMACKey) < 32 {
		return nil, fmt.Errorf("DATABASE_URL and independent encryption/HMAC secrets required")
	}
	if c.Scheduler.MaxInflight < 1 || c.Scheduler.MaxSyncWaiters < 1 || c.Scheduler.MaxQueuedGlobal < 1 || c.Scheduler.MaxQueuedPerTenant < 1 || c.Scheduler.QueueTimeout <= 0 || c.Scheduler.AttemptTimeout <= 0 || c.Scheduler.MaxAttempts < 1 || c.Scheduler.MaxAttempts > 2 || c.Scheduler.RetryPerMinute < 1 {
		return nil, fmt.Errorf("invalid scheduler limits")
	}
	if c.Scheduler.UnknownHold < 0 || c.Scheduler.ConfirmedUpstreamMaxExecution < 0 {
		return nil, fmt.Errorf("invalid concurrency hold duration")
	}
	if p := c.Embeddings; p != nil && (p.AttemptTimeout <= 0 || p.QueueTimeout <= 0 || p.IOTimeout <= 0 || p.IOTimeout > p.AttemptTimeout || p.MaxInflight < 1 || p.MaxInflight > c.Scheduler.MaxInflight || p.MaxPerGrant < 1 || p.MaxPerGrant > p.MaxInflight) {
		return nil, fmt.Errorf("invalid embeddings concurrency or timeout policy")
	}
	if c.Limits.BodyBytes < 1 || c.Limits.ResponseBytes < 1 || c.Limits.SSEEventBytes < 1 || c.Limits.BatchBytes < 1 || c.Limits.BatchItems < 1 || c.Limits.StorageBytes < 1 || c.Limits.IOTimeout <= 0 || c.Limits.Retention <= 0 || c.Limits.MetadataDays < 1 {
		return nil, fmt.Errorf("invalid storage or I/O limits")
	}
	if _, err = time.LoadLocation(c.Timezone); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, d := range c.Domains {
		if seen[d.ID] || d.ID == "" || !d.ValidRate() || d.MaxInflight < 1 || d.Source == "" {
			return nil, fmt.Errorf("invalid quota domain %s", d.ID)
		}
		seen[d.ID] = true
	}
	for _, g := range c.Grants {
		if err = c.ValidateGrant(g); err != nil {
			return nil, err
		}
	}
	if c.Profile == "production" {
		u, e := url.Parse(c.PublicURL)
		if e != nil || u.Scheme != "https" || c.OIDC.Issuer == "" {
			return nil, fmt.Errorf("production requires HTTPS public_url and OIDC")
		}
	}
	return &c, nil
}

func httpsOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && raw == "https://"+u.Host
}

const SoCLaaSOrigin = "https://soclaas-api.comp.nus.edu.sg"

func SoCLaaSRef(owner string) string   { return "soclaas/" + owner }
func SoCLaaSGrant(owner string) string { return "soclaas-" + owner }

func (c *Config) ValidateGrant(g domain.Grant) error {
	if c.Profile == "soclaas" {
		if g.BaseURL != SoCLaaSOrigin {
			return fmt.Errorf("only the SoCLaaS API origin is allowed")
		}
		if g.OwnerID == "" || g.SecretRef != SoCLaaSRef(g.OwnerID) || g.ID != SoCLaaSGrant(g.OwnerID) {
			return fmt.Errorf("SoCLaaS grant must match the configured key owner")
		}
		if len(g.Domains) != 2 || !slices.Contains(g.Domains, "soclaas") || !slices.Contains(g.Domains, g.ID) {
			return fmt.Errorf("both shared and owner quota domains are required")
		}
		if !slices.Contains(g.Members, g.OwnerID) {
			return fmt.Errorf("grant must include its owner")
		}
	}
	if len(c.Grants) > 0 {
		allowed := false
		for _, known := range c.Grants {
			if known.BaseURL == g.BaseURL {
				allowed = true
			}
		}
		if !allowed {
			return fmt.Errorf("upstream origin is not in deployment allowlist")
		}
	}
	u, err := url.Parse(g.BaseURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(c.Profile == "mock" && u.Scheme == "http")) {
		return fmt.Errorf("invalid upstream origin")
	}
	if g.ID == "" || g.AuthorizationRef == "" || g.ProjectID == "" || len(g.Members) == 0 || len(g.Domains) == 0 || len(g.Models) == 0 || g.ExpiresAt.IsZero() || g.Share <= 0 || math.IsNaN(g.Share) || math.IsInf(g.Share, 0) {
		return fmt.Errorf("grant scope, authorization, capacity and expiry required")
	}
	if g.Status != "active" && g.Status != "paused" && g.Status != "revoked" {
		return fmt.Errorf("invalid grant status")
	}
	if _, ok := c.SecretEnv[g.SecretRef]; !ok {
		return fmt.Errorf("secret reference is not allowlisted")
	}
	if g.Status == "active" {
		if _, e := c.Secret(g.SecretRef); e != nil {
			return fmt.Errorf("active grant secret is unavailable")
		}
	}
	if !g.Shared && g.OwnerID != "" {
		for _, member := range g.Members {
			if member != g.OwnerID {
				return fmt.Errorf("exclusive resources may only name their owner")
			}
		}
	}
	seen := map[string]bool{}
	for _, id := range g.Domains {
		found := false
		for _, d := range c.Domains {
			if d.ID == id {
				found = true
			}
		}
		if !found || seen[id] {
			return fmt.Errorf("unknown or repeated quota domain")
		}
		seen[id] = true
	}
	return nil
}
func (c *Config) Secret(ref string) (string, error) {
	env, ok := c.SecretEnv[ref]
	if !ok {
		return "", fmt.Errorf("secret_not_allowed")
	}
	v := os.Getenv(env)
	if v == "" {
		return "", fmt.Errorf("secret_unavailable")
	}
	return v, nil
}
