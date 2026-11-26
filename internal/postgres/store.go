package postgres

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/secure"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

const SchemaVersion = 4

type Store struct {
	Writes  *WriteTelemetry
	Pool    *pgxpool.Pool
	Reports *pgxpool.Pool
	Vault   *secure.Vault
	Config  *config.Config
	leader  *pgxpool.Conn
}

func Open(ctx context.Context, c *config.Config) (*Store, error) {
	v, e := secure.New(c.EncryptionKey, c.HMACKey)
	if e != nil {
		return nil, e
	}
	pc, e := pgxpool.ParseConfig(c.DatabaseURL)
	if e != nil {
		return nil, e
	}
	writes := &WriteTelemetry{}
	pc.ConnConfig.Tracer = writes
	pc.MaxConns = 16
	pc.ConnConfig.RuntimeParams["statement_timeout"] = "10000"
	p, e := pgxpool.NewWithConfig(ctx, pc)
	if e != nil {
		return nil, e
	}
	rc := pc.Copy()
	rc.MaxConns = 3
	rc.ConnConfig.RuntimeParams["statement_timeout"] = "120000"
	r, e := pgxpool.NewWithConfig(ctx, rc)
	if e != nil {
		p.Close()
		return nil, e
	}
	return &Store{Writes: writes, Pool: p, Reports: r, Vault: v, Config: c}, nil
}
func (s *Store) Close() {
	if s.leader != nil {
		s.leader.Conn().Close(context.Background())
		s.leader.Release()
	}
	s.Reports.Close()
	s.Pool.Close()
}
func (s *Store) Migrate(ctx context.Context) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(8314700)"); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations(version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); e != nil {
		return e
	}
	entries, e := migrations.ReadDir("migrations")
	if e != nil {
		return e
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		prefix, _, _ := strings.Cut(entry.Name(), "_")
		version, e := strconv.Atoi(prefix)
		if e != nil {
			return e
		}
		var applied bool
		if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)", version).Scan(&applied); e != nil {
			return e
		}
		if !applied {
			b, e := migrations.ReadFile("migrations/" + entry.Name())
			if e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, string(b)); e != nil {
				return e
			}
		}
	}

	return tx.Commit(ctx)
}
func (s *Store) CheckSchema(ctx context.Context) error {
	var n int
	if e := s.Pool.QueryRow(ctx, "SELECT max(version) FROM schema_migrations").Scan(&n); e != nil {
		return e
	}
	if n != SchemaVersion {
		return fmt.Errorf("unsupported schema %d", n)
	}
	return nil
}
func (s *Store) AcquireLeader(ctx context.Context) error {
	c, e := s.Pool.Acquire(ctx)
	if e != nil {
		return e
	}
	var ok bool
	e = c.QueryRow(ctx, "SELECT pg_try_advisory_lock(8314701)").Scan(&ok)
	if e != nil || !ok {
		c.Release()
		return fmt.Errorf("active scheduler exists")
	}
	s.leader = c
	return nil
}
func (s *Store) LeaderAlive(ctx context.Context) error {
	if s.leader == nil {
		return errors.New("no scheduler leadership")
	}
	return s.leader.Ping(ctx)
}
func (s *Store) Seed(ctx context.Context) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "INSERT INTO tenants(id,name,role,reports_enabled) VALUES('__system','System discovery','member',false) ON CONFLICT DO NOTHING"); e != nil {
		return e
	}
	for _, t := range s.Config.Tenants {
		if _, e = tx.Exec(ctx, "INSERT INTO tenants(id,name,role,email) VALUES($1,$2,$3,$4) ON CONFLICT(id) DO NOTHING", t.ID, t.Name, t.Role, t.Email); e != nil {
			return e
		}
		token := os.Getenv(t.TokenEnv)
		if token != "" {
			if len(token) < 24 {
				return fmt.Errorf("token too short")
			}
			_, e = tx.Exec(ctx, "INSERT INTO tokens(digest,tenant_id,prefix) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", s.Vault.Digest("token", []byte(token)), t.ID, token[:8])
			if e != nil {
				return e
			}
		}
	}
	for _, d := range s.Config.Domains {
		b, _ := json.Marshal(d)
		if _, e = tx.Exec(ctx, "INSERT INTO quota_domains(id,config) VALUES($1,$2) ON CONFLICT DO NOTHING", d.ID, b); e != nil {
			return e
		}
	}
	for _, g := range s.Config.Grants {
		g.Version = 1
		b, _ := json.Marshal(g)
		if _, e = tx.Exec(ctx, "INSERT INTO grants(id,data,version) VALUES($1,$2,1) ON CONFLICT DO NOTHING", g.ID, b); e != nil {
			return e
		}
		for _, m := range g.Members {
			if _, e = tx.Exec(ctx, "INSERT INTO grant_members VALUES($1,$2) ON CONFLICT DO NOTHING", g.ID, m); e != nil {
				return e
			}
		}
		for _, d := range g.Domains {
			if _, e = tx.Exec(ctx, "INSERT INTO grant_domains VALUES($1,$2) ON CONFLICT DO NOTHING", g.ID, d); e != nil {
				return e
			}
		}
	}
	b, _ := json.Marshal(map[string]any{"profile": s.Config.Profile, "domains": s.Config.Domains, "scheduler": s.Config.Scheduler})
	_, e = tx.Exec(ctx, "INSERT INTO config_revisions(hash,data) VALUES($1,$2) ON CONFLICT DO NOTHING", s.Config.Hash, b)
	if e != nil {
		return e
	}
	return tx.Commit(ctx)
}

// ActiveOwner checks the caller's own grant, independently of which shared
// resource the scheduler may later select. No upstream key is sent to Postgres.
func (s *Store) ActiveOwner(ctx context.Context, owner string) (domain.Principal, error) {
	var p domain.Principal
	err := s.Pool.QueryRow(ctx, `SELECT t.id,t.name,t.role,t.email
 FROM tenants t JOIN grant_members m ON m.tenant_id=t.id JOIN grants g ON g.id=m.grant_id
 WHERE t.id=$1 AND g.id=$2 AND g.data->>'owner_id'=t.id AND g.data->>'secret_ref'=$3
 AND g.data->>'base_url'=$4 AND g.data->>'status'='active'
 AND (g.data->>'expires_at')::timestamptz>now()`,
		owner, config.SoCLaaSGrant(owner), config.SoCLaaSRef(owner), config.SoCLaaSOrigin).Scan(&p.TenantID, &p.Name, &p.Role, &p.Email)
	return p, err
}

// AuthenticateDigest checks token ownership and liveness for both API and browser requests.
func (s *Store) AuthenticateDigest(ctx context.Context, digest string) (domain.Principal, error) {
	var p domain.Principal
	e := s.Pool.QueryRow(ctx, `SELECT t.id,t.name,t.role,t.email FROM tokens k JOIN tenants t ON t.id=k.tenant_id WHERE k.digest=$1 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>now())`, digest).Scan(&p.TenantID, &p.Name, &p.Role, &p.Email)
	return p, e
}
func (s *Store) Principal(ctx context.Context, id string) (domain.Principal, error) {
	var p domain.Principal
	e := s.Pool.QueryRow(ctx, "SELECT id,name,role,email FROM tenants WHERE id=$1", id).Scan(&p.TenantID, &p.Name, &p.Role, &p.Email)
	return p, e
}
func (s *Store) Grants(ctx context.Context) ([]domain.Grant, error) {
	rows, e := s.Pool.Query(ctx, "SELECT data FROM grants ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Grant{}
	for rows.Next() {
		var b []byte
		var g domain.Grant
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &g); e != nil {
			return nil, e
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
func (s *Store) UpdateGrant(ctx context.Context, actor string, g domain.Grant, expected int64, create bool) error {
	tx, e := s.Pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	g.Version = expected + 1
	b, _ := json.Marshal(g)
	if create {
		_, e = tx.Exec(ctx, "INSERT INTO grants(id,data,version) VALUES($1,$2,$3)", g.ID, b, g.Version)
	} else {
		tag, err := tx.Exec(ctx, "UPDATE grants SET data=$2,version=$3 WHERE id=$1 AND version=$4", g.ID, b, g.Version, expected)
		e = err
		if e == nil && tag.RowsAffected() != 1 {
			return domain.ErrConflict
		}
	}
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "DELETE FROM grant_members WHERE grant_id=$1", g.ID); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "DELETE FROM grant_domains WHERE grant_id=$1", g.ID); e != nil {
		return e
	}
	for _, m := range g.Members {
		if _, e = tx.Exec(ctx, "INSERT INTO grant_members VALUES($1,$2)", g.ID, m); e != nil {
			return e
		}
	}
	for _, d := range g.Domains {
		if _, e = tx.Exec(ctx, "INSERT INTO grant_domains VALUES($1,$2)", g.ID, d); e != nil {
			return e
		}
	}
	if _, e = tx.Exec(ctx, "INSERT INTO audit_events(actor,action,object_id,data) VALUES($1,'grant.update',$2,$3)", actor, g.ID, b); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
func (s *Store) SetDomain(ctx context.Context, id, reason string, until *time.Time) error {
	_, e := s.Pool.Exec(ctx, `UPDATE quota_domains SET frozen_reason=$2,
        cooldown_until=CASE WHEN $3::timestamptz IS NULL THEN NULL ELSE GREATEST(cooldown_until,$3) END
        WHERE id=$1 AND ($3::timestamptz IS NULL OR frozen_reason IS NULL)`, id, nullable(reason), until)
	return e
}
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
func notFound(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return e
}

// Keep UUID columns indexable on the per-delivery path. Invalid IDs must
// still behave as missing resources, without a query or a PostgreSQL cast error.
func requestKey(id string) (pgtype.UUID, bool) {
	var key pgtype.UUID
	valid := key.Scan(id) == nil && key.Valid && key.String() == id
	return key, valid
}

func (s *Store) Request(ctx context.Context, tenant, id string) (domain.Request, error) {
	var r domain.Request
	var b []byte
	key, ok := requestKey(id)
	if !ok {
		return r, domain.ErrNotFound
	}
	e := s.Pool.QueryRow(ctx, "SELECT data FROM requests WHERE tenant_id=$1 AND id=$2", tenant, key).Scan(&b)
	if e == nil {
		e = json.Unmarshal(b, &r)
	}
	return r, notFound(e)
}
func (s *Store) Attempts(ctx context.Context, tenant, id string) ([]domain.Attempt, error) {
	key, ok := requestKey(id)
	if !ok {
		return []domain.Attempt{}, nil
	}
	rows, e := s.Pool.Query(ctx, "SELECT data FROM attempts WHERE tenant_id=$1 AND request_id=$2 ORDER BY ordinal", tenant, key)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Attempt{}
	for rows.Next() {
		var b []byte
		var a domain.Attempt
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &a); e != nil {
			return nil, e
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
func (s *Store) Payload(ctx context.Context, r domain.Request) ([]byte, error) {
	var b []byte
	e := s.Pool.QueryRow(ctx, "SELECT ciphertext FROM payloads WHERE request_id=$1 AND tenant_id=$2 AND expires_at>now()", r.ID, r.TenantID).Scan(&b)
	if e != nil {
		return nil, e
	}
	return s.Vault.Decrypt(r.TenantID, b)
}
func (s *Store) Result(ctx context.Context, tenant, id string) ([]byte, error) {
	var b []byte
	e := s.Pool.QueryRow(ctx, "SELECT ciphertext FROM results WHERE request_id=$1 AND tenant_id=$2 AND expires_at>now()", id, tenant).Scan(&b)
	if e != nil {
		return nil, notFound(e)
	}
	return s.Vault.Decrypt(tenant, b)
}
func saveRequest(ctx context.Context, tx pgx.Tx, r domain.Request, expected int64) error {
	b, _ := json.Marshal(r)
	tag, e := tx.Exec(ctx, `UPDATE requests SET state=$3,version=$4,lease_epoch=$5,ready_at=$6,finished_at=$7,data=$8 WHERE id=$1 AND tenant_id=$2 AND version=$9`, r.ID, r.TenantID, r.State, r.Version, r.LeaseEpoch, r.ReadyAt, r.FinishedAt, b, expected)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}
func event(ctx context.Context, tx pgx.Tx, r domain.Request) error {
	_, e := tx.Exec(ctx, "INSERT INTO events(tenant_id,request_id,kind) VALUES($1,$2,$3)", r.TenantID, r.ID, string(r.State))
	return e
}
func (s *Store) Save(ctx context.Context, r domain.Request, expected int64) error {
	tx, e := s.beginCapacityTransaction(ctx, s.Pool)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if e = saveRequest(ctx, tx, r, expected); e != nil {
		return e
	}
	if e = event(ctx, tx, r); e != nil {
		return e
	}
	return tx.Commit(ctx)
}
