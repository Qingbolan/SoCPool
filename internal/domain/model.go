package domain

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

type State string

const (
	Queued      State = "queued"
	Leased      State = "leased"
	Sending     State = "sending"
	RetryWait   State = "retry_wait"
	Succeeded   State = "succeeded"
	Failed      State = "failed"
	Partial     State = "partial"
	Unknown     State = "unknown"
	Cancelled   State = "cancelled"
	Expired     State = "expired"
	Interrupted State = "interrupted"
)

func (s State) Terminal() bool {
	switch s {
	case Succeeded, Failed, Partial, Unknown, Cancelled, Expired, Interrupted:
		return true
	}
	return false
}
func (s State) Can(next State) bool {
	switch s {
	case Queued:
		return next == Leased || next == Cancelled || next == Expired || next == Interrupted || next == Failed
	case Leased:
		return next == Sending || next == Queued || next == Cancelled || next == Interrupted || next == Expired
	case Sending:
		return next == Succeeded || next == Failed || next == Partial || next == Unknown || next == Cancelled || next == RetryWait
	case RetryWait:
		return next == Queued || next == Cancelled || next == Expired || next == Interrupted
	}
	return false
}

type Request struct {
	ID                string     `json:"request_id"`
	TenantID          string     `json:"tenant_id"`
	RunID             string     `json:"run_id,omitempty"`
	ExperimentID      string     `json:"experiment_id,omitempty"`
	BatchID           string     `json:"batch_id,omitempty"`
	CustomID          string     `json:"custom_id,omitempty"`
	TaskID            string     `json:"task_id,omitempty"`
	MethodID          string     `json:"method_id,omitempty"`
	Endpoint          string     `json:"endpoint"`
	Model             string     `json:"model"`
	Kind              string     `json:"kind"`
	Mode              string     `json:"mode"`
	Stream            bool       `json:"stream"`
	State             State      `json:"status"`
	Version           int64      `json:"version"`
	LeaseEpoch        int64      `json:"lease_epoch"`
	AttemptCount      int        `json:"attempt_count"`
	AcceptedAt        time.Time  `json:"accepted_at"`
	ReadyAt           time.Time  `json:"ready_at"`
	Deadline          time.Time  `json:"deadline"`
	FinishedAt        *time.Time `json:"finished_at"`
	CancelRequested   bool       `json:"cancel_requested"`
	BodyDigest        string     `json:"-"`
	IdemDigest        string     `json:"-"`
	ReservationTokens int64      `json:"reservation_tokens"`
	PinnedGrant       string     `json:"pinned_grant,omitempty"`
	UpstreamOutcome   string     `json:"upstream_outcome"`
	DeliveryOutcome   string     `json:"delivery_outcome"`
	ErrorCode         string     `json:"error_code,omitempty"`
	Timing            Timing     `json:"timing"`
	Quality           string     `json:"measurement_quality"`
	ProcessEpoch      string     `json:"process_epoch"`
}

func (r *Request) Transition(next State, now time.Time) error {
	if !r.State.Can(next) {
		return errors.New("invalid_state_transition")
	}
	r.State = next
	r.Version++
	if next.Terminal() {
		r.FinishedAt = &now
	}
	return nil
}

type Timing struct {
	QueueMS            float64  `json:"queue_time_ms"`
	RetryWaitMS        float64  `json:"retry_wait_ms"`
	UpstreamLatencyMS  *float64 `json:"upstream_latency_ms"`
	UpstreamTotalMS    *float64 `json:"upstream_total_ms"`
	EndToEndMS         *float64 `json:"end_to_end_ms"`
	JobLatencyMS       *float64 `json:"job_latency_ms"`
	GatewayExclusiveMS *float64 `json:"gateway_exclusive_ms"`
	FirstOutputMS      *float64 `json:"first_output_ms"`
	TTFTMS             *float64 `json:"ttft_ms"`
}
type Usage struct {
	Input  *int64 `json:"input_tokens"`
	Output *int64 `json:"output_tokens"`
	Cached *int64 `json:"cached_tokens"`
	Source string `json:"source"`
}
type Attempt struct {
	ID                  string          `json:"attempt_id"`
	RequestID           string          `json:"request_id"`
	TenantID            string          `json:"tenant_id"`
	Ordinal             int             `json:"ordinal"`
	LeaseEpoch          int64           `json:"lease_epoch"`
	GrantID             string          `json:"grant_id"`
	GrantAlias          string          `json:"grant_alias"`
	OwnerID             string          `json:"owner_snapshot"`
	Domains             []string        `json:"domain_snapshot"`
	PolicyVersion       int64           `json:"policy_version"`
	IntentAt            time.Time       `json:"intent_at"`
	StartAt             *time.Time      `json:"start_at"`
	EndAt               *time.Time      `json:"end_at"`
	DurationMS          *float64        `json:"duration_ms"`
	TTFBMS              *float64        `json:"ttfb_ms"`
	FirstOutputMS       *float64        `json:"first_output_ms"`
	OutputKind          string          `json:"output_kind,omitempty"`
	Status              int             `json:"upstream_status"`
	ProviderCode        json.RawMessage `json:"upstream_code,omitempty"`
	ProviderType        string          `json:"upstream_type,omitempty"`
	RetryAfter          string          `json:"retry_after,omitempty"`
	State               State           `json:"state"`
	FailurePhase        string          `json:"failure_phase,omitempty"`
	RetryReason         string          `json:"retry_reason,omitempty"`
	Usage               Usage           `json:"usage"`
	Quality             string          `json:"measurement_quality"`
	ProcessEpoch        string          `json:"process_epoch"`
	DownstreamBlockedMS float64         `json:"downstream_blocked_ms"`
	BufferHighWatermark int             `json:"buffer_high_watermark"`
}
type Grant struct {
	CapabilityModels []string            `json:"capability_models" yaml:"capability_models"`
	CapabilityAt     *time.Time          `json:"capability_at,omitempty" yaml:"-"`
	ID               string              `json:"id" yaml:"id"`
	Alias            string              `json:"alias" yaml:"alias"`
	OwnerID          string              `json:"owner_id" yaml:"owner_id"`
	ProjectID        string              `json:"project_id" yaml:"project_id"`
	Members          []string            `json:"members" yaml:"members"`
	Domains          []string            `json:"domains" yaml:"domains"`
	Models           map[string][]string `json:"models" yaml:"models"`
	SecretRef        string              `json:"secret_ref,omitempty" yaml:"secret_ref"`
	BaseURL          string              `json:"base_url" yaml:"base_url"`
	Status           string              `json:"status" yaml:"status"`
	Reason           string              `json:"reason,omitempty" yaml:"reason"`
	Version          int64               `json:"version" yaml:"version"`
	ExpiresAt        time.Time           `json:"expires_at" yaml:"expires_at"`
	AuthorizationRef string              `json:"authorization_ref" yaml:"authorization_ref"`
	Shared           bool                `json:"shared" yaml:"shared"`
	Share            float64             `json:"share" yaml:"share"`
}

func (g Grant) Allows(r Request, now time.Time) bool {
	if g.Status != "active" || !g.ExpiresAt.After(now) || (r.PinnedGrant != "" && r.PinnedGrant != g.ID) {
		return false
	}
	if r.Kind == "system" {
		return r.PinnedGrant == g.ID && r.Endpoint == "/v1/models"
	}
	if g.CapabilityModels != nil {
		found := false
		for _, model := range g.CapabilityModels {
			if model == r.Model {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	if r.Mode == "isolation" && (g.Shared || g.OwnerID != r.TenantID) {
		return false
	}
	member := false
	for _, id := range g.Members {
		if id == r.TenantID {
			member = true
		}
	}
	if !member {
		return false
	}
	for _, ep := range g.Models[r.Model] {
		if ep == r.Endpoint {
			return true
		}
	}
	return false
}

type Principal struct {
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Email    string `json:"email,omitempty"`
}
type Batch struct {
	ID        string         `json:"id"`
	TenantID  string         `json:"tenant_id"`
	State     string         `json:"status"`
	Total     int            `json:"total"`
	Counts    map[string]int `json:"counts"`
	CreatedAt time.Time      `json:"created_at"`
	ExpiresAt time.Time      `json:"expires_at"`
}
type Experiment struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}
type Run struct {
	ID           string          `json:"id"`
	TenantID     string          `json:"tenant_id"`
	ExperimentID string          `json:"experiment_id"`
	Mode         string          `json:"mode"`
	Manifest     json.RawMessage `json:"manifest"`
	PolicyHash   string          `json:"policy_hash"`
	CreatedAt    time.Time       `json:"created_at"`
	FinishedAt   *time.Time      `json:"finished_at"`
	ClientWallMS *float64        `json:"client_wall_ms"`
	Samples      *int            `json:"samples"`
	Status       string          `json:"status"`
}

func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
func Millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
func Ptr[T any](v T) *T              { return &v }
