package app

import (
	"encoding/json"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/secure"
	"regexp"
	"time"
)

type Labels struct {
	ExperimentID   string
	RunID          string
	TaskID         string
	MethodID       string
	Mode           string
	IdempotencyKey string
}

var modelPattern = regexp.MustCompile(`^[a-zA-Z0-9_./:-]{1,256}$`)
var labelPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

type ValidationError struct {
	Code  string
	Field string
}

func (e *ValidationError) Error() string { return e.Code + ": " + e.Field }
func reject(code, field string) error    { return &ValidationError{code, field} }
func Prepare(c *config.Config, v *secure.Vault, p domain.Principal, endpoint string, body []byte, labels Labels, grants []domain.Grant, kind, epoch string) (domain.Request, []byte, error) {
	r := domain.Request{}
	if endpoint != "/v1/chat/completions" && endpoint != "/v1/embeddings" && endpoint != "/v1/responses" {
		return r, nil, reject("unsupported_endpoint", "endpoint")
	}
	for _, s := range []string{labels.ExperimentID, labels.RunID, labels.TaskID, labels.MethodID} {
		if s != "" && !labelPattern.MatchString(s) {
			return r, nil, reject("invalid_label", "headers")
		}
	}
	if len(labels.IdempotencyKey) > 256 {
		return r, nil, reject("invalid_idempotency_key", "Idempotency-Key")
	}
	if labels.Mode == "" {
		labels.Mode = "throughput"
	}
	if labels.Mode != "throughput" && labels.Mode != "benchmark" && labels.Mode != "isolation" {
		return r, nil, reject("invalid_mode", "mode")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields == nil {
		return r, nil, reject("invalid_json", "body")
	}
	var model string
	if json.Unmarshal(fields["model"], &model) != nil || !modelPattern.MatchString(model) {
		return r, nil, reject("invalid_model", "model")
	}
	var stream bool
	if b, ok := fields["stream"]; ok && json.Unmarshal(b, &stream) != nil {
		return r, nil, reject("invalid_stream", "stream")
	}
	if stream && (kind == "batch" || endpoint == "/v1/embeddings") {
		return r, nil, reject("stream_not_supported", "stream")
	}
	if endpoint == "/v1/chat/completions" {
		var m []struct {
			Role      string          `json:"role"`
			Content   json.RawMessage `json:"content"`
			ToolCalls json.RawMessage `json:"tool_calls"`
		}
		if json.Unmarshal(fields["messages"], &m) != nil || len(m) == 0 {
			return r, nil, reject("messages_required", "messages")
		}
		for i, message := range m {
			validRole := false
			for _, role := range []string{"system", "developer", "user", "assistant", "tool"} {
				if message.Role == role {
					validRole = true
				}
			}
			if !validRole {
				return r, nil, reject("invalid_message_role", fmt.Sprintf("messages[%d].role", i))
			}
			if len(message.Content) == 0 && len(message.ToolCalls) == 0 {
				return r, nil, reject("message_content_required", fmt.Sprintf("messages[%d]", i))
			}
			if len(message.Content) > 0 && string(message.Content) != "null" {
				var text string
				var parts []map[string]json.RawMessage
				if json.Unmarshal(message.Content, &text) != nil && json.Unmarshal(message.Content, &parts) != nil {
					return r, nil, reject("invalid_content", fmt.Sprintf("messages[%d].content", i))
				}
			}
		}

	}
	if endpoint == "/v1/embeddings" || endpoint == "/v1/responses" {
		if b := fields["input"]; len(b) == 0 || string(b) == "null" {
			return r, nil, reject("input_required", "input")
		}
	}
	for _, k := range []string{"audio", "modalities"} {
		if _, ok := fields[k]; ok {
			return r, nil, reject("unsupported_feature", k)
		}
	}
	if endpoint == "/v1/responses" {
		for _, k := range []string{"previous_response_id", "conversation", "background"} {
			if b, ok := fields[k]; ok && string(b) != "false" && string(b) != "null" {
				return r, nil, reject("stateless_responses_only", k)
			}
		}
		if b, ok := fields["store"]; ok && string(b) != "false" {
			return r, nil, reject("store_must_be_false", "store")
		}
		fields["store"] = json.RawMessage("false")
		var ts []struct {
			Type string `json:"type"`
		}
		if b, ok := fields["tools"]; ok {
			if json.Unmarshal(b, &ts) != nil {
				return r, nil, reject("invalid_tools", "tools")
			}
			for _, t := range ts {
				if t.Type != "function" {
					return r, nil, reject("hosted_tools_not_supported", "tools")
				}
			}
		}
	}
	canonical, _ := json.Marshal(fields)
	now := time.Now()
	policy := c.Policy(endpoint)
	timeout := policy.QueueTimeout + policy.AttemptTimeout
	if kind == "batch" {
		timeout = 24 * time.Hour
	}
	r = domain.Request{ID: domain.NewID(), TenantID: p.TenantID, RunID: labels.RunID, ExperimentID: labels.ExperimentID, TaskID: labels.TaskID, MethodID: labels.MethodID, Endpoint: endpoint, Model: model, Kind: kind, Mode: labels.Mode, Stream: stream, State: domain.Queued, Version: 1, AcceptedAt: now, ReadyAt: now, Deadline: now.Add(timeout), Quality: "complete", ProcessEpoch: epoch, DeliveryOutcome: "pending"}
	route := false
	hardBudget := false
	for _, g := range grants {
		if g.Allows(r, now) {
			route = true
			for _, id := range g.Domains {
				for _, d := range c.Domains {
					if d.ID == id && d.TokenLimit > 0 {
						hardBudget = true
					}
				}
			}
		}
	}
	if !route {
		return r, nil, reject("no_authorized_route", "model")
	}
	if hardBudget {
		var max int64
		for _, k := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
			if b, ok := fields[k]; ok {
				if json.Unmarshal(b, &max) != nil || max <= 0 {
					return r, nil, reject("output_upper_bound_required", k)
				}
				break
			}
		}
		if max == 0 || c.Profile != "mock" {
			return r, nil, reject("reliable_token_upper_bound_required", "max_output_tokens")
		}
		r.ReservationTokens = int64(len(canonical)) + max
	}
	semantics, _ := json.Marshal([]any{json.RawMessage(canonical), labels.ExperimentID, labels.RunID, labels.TaskID, labels.MethodID, labels.Mode})
	r.BodyDigest = v.Digest(p.TenantID, semantics)
	if labels.IdempotencyKey != "" {
		r.IdemDigest = v.Digest(p.TenantID+":"+endpoint, []byte(labels.IdempotencyKey))
	}
	return r, canonical, nil
}
func Describe(err error) string { return fmt.Sprint(err) }
