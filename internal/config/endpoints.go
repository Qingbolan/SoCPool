package config

import (
	"time"

	"github.com/Qingbolan/SoCPool/internal/domain"
)

const EmbeddingsPath = "/v1/embeddings"

type EndpointPolicy struct {
	QueueTimeout   time.Duration `yaml:"queue_timeout_sync"`
	AttemptTimeout time.Duration `yaml:"attempt_timeout"`
	IOTimeout      time.Duration `yaml:"io_timeout"`
	MaxInflight    int           `yaml:"max_inflight"`
	MaxPerGrant    int           `yaml:"max_inflight_per_grant"`
}

func (c *Config) Policy(endpoint string) EndpointPolicy {
	if endpoint == EmbeddingsPath && c.Embeddings != nil {
		return *c.Embeddings
	}
	return EndpointPolicy{QueueTimeout: c.Scheduler.QueueTimeout, AttemptTimeout: c.Scheduler.AttemptTimeout, IOTimeout: c.Limits.IOTimeout, MaxInflight: c.Scheduler.MaxInflight}
}

// UnknownHold is a local grace period, not evidence of provider completion.
func (c *Config) UnknownHold() time.Duration {
	if c.Scheduler.UnknownHold > 0 {
		return c.Scheduler.UnknownHold
	}
	return 30 * time.Second
}

// PendingUntil covers the longest local attempt plus a bounded recovery hold.
func (c *Config) PendingUntil(endpoint string, start time.Time) time.Time {
	grace := c.Scheduler.ConfirmedUpstreamMaxExecution
	if grace == 0 {
		grace = c.UnknownHold()
	}
	return start.Add(c.Policy(endpoint).AttemptTimeout).Add(grace)
}

// HoldUntil is shared by the live scheduler and the durable settlement.
func (c *Config) HoldUntil(r domain.Request, a domain.Attempt) time.Time {
	if a.StartAt == nil || (a.State != domain.Unknown && !r.CancelRequested) {
		return time.Time{}
	}
	if c.Scheduler.ConfirmedUpstreamMaxExecution > 0 || a.EndAt == nil {
		return c.PendingUntil(r.Endpoint, *a.StartAt)
	}
	return a.EndAt.Add(c.UnknownHold())
}
