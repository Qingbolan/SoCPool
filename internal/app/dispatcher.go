package app

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"github.com/Qingbolan/SoCPool/internal/quota"
	"github.com/Qingbolan/SoCPool/internal/scheduling"
	"github.com/Qingbolan/SoCPool/internal/upstream"
)

type DispatchStore interface {
	Pending(context.Context) ([]domain.Request, error)
	Grants(context.Context) ([]domain.Grant, error)
	Domains(context.Context) ([]quota.Domain, error)
	Claim(context.Context, *domain.Request) error
	BeginSend(context.Context, *domain.Request, domain.Attempt, int64) error
	MarkStart(context.Context, domain.Attempt) error
	CommitOutcome(context.Context, domain.Request, domain.Attempt, int64, []byte) error
	Save(context.Context, domain.Request, int64) error
	Payload(context.Context, domain.Request) ([]byte, error)
	SetDomain(context.Context, string, string, *time.Time) error
	UpdateGrant(context.Context, string, domain.Grant, int64, bool) error
	LeaderAlive(context.Context) error
	UpdateDomain(context.Context, string, quota.Domain, int64) error
}
type Executor interface {
	Execute(context.Context, domain.Request, domain.Grant, []byte, upstream.Sink, func(time.Time) error) upstream.Outcome
}
type Result struct {
	Request domain.Request
	Outcome upstream.Outcome
}
type work struct {
	request domain.Request
	attempt domain.Attempt
	grant   domain.Grant
	body    []byte
	sink    upstream.Sink
	ctx     context.Context
}
type started struct {
	id  string
	at  time.Time
	ack chan error
}
type completed struct {
	id       string
	out      upstream.Outcome
	end      time.Time
	duration float64
}
type pending struct {
	route   scheduling.Choice
	request domain.Request
	body    []byte
	sink    upstream.Sink
	done    chan Result
	cancel  context.CancelFunc
	attempt domain.Attempt
	start   time.Time
}
type command struct {
	kind     string
	request  domain.Request
	body     []byte
	sink     upstream.Sink
	done     chan Result
	id       string
	ack      chan error
	requests []domain.Request
	domain   quota.Domain
	expected int64
	actor    string
	err      error
}
type Dispatcher struct {
	store           DispatchStore
	executor        Executor
	cfg             *config.Config
	ledger          *quota.Ledger
	queue           *scheduling.FairQueue
	items           map[string]*pending
	grants          []domain.Grant
	commands        chan command
	jobs            chan work
	starts          chan started
	finishes        chan completed
	healthy         atomic.Bool
	status          atomic.Value
	epoch           string
	inflight        int
	handoff         string
	reconciling     bool
	retired         map[string]bool
	nextMaintenance time.Time
	resources       scheduling.Resources
	scans           uint64
	retryTimes      []time.Time
	holds           map[string]held
	embeddings      map[string]string
	wg              sync.WaitGroup
}

func NewDispatcher(c *config.Config, s DispatchStore, e Executor, l *quota.Ledger) *Dispatcher {
	d := &Dispatcher{store: s, executor: e, cfg: c, ledger: l, queue: scheduling.New(), items: map[string]*pending{}, commands: make(chan command, 256), jobs: make(chan work), starts: make(chan started, c.Scheduler.MaxInflight), finishes: make(chan completed, c.Scheduler.MaxInflight), epoch: domain.NewID(), holds: map[string]held{}, embeddings: map[string]string{}}
	d.status.Store(map[string]any{"status": "starting"})
	return d
}
func (d *Dispatcher) Epoch() string          { return d.epoch }
func (d *Dispatcher) Healthy() bool          { return d.healthy.Load() }
func (d *Dispatcher) Status() map[string]any { return d.status.Load().(map[string]any) }

func (d *Dispatcher) Submit(ctx context.Context, r domain.Request, body []byte, sink upstream.Sink) (<-chan Result, error) {
	done := make(chan Result, 1)
	ack := make(chan error, 1)
	select {
	case d.commands <- command{kind: "submit", request: r, body: body, sink: sink, done: done, ack: ack}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case e := <-ack:
		return done, e
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (d *Dispatcher) Cancel(ctx context.Context, id string) error {
	return d.send(ctx, command{kind: "cancel", id: id})
}
func (d *Dispatcher) Refresh(ctx context.Context) error { return d.send(ctx, command{kind: "refresh"}) }
func (d *Dispatcher) send(ctx context.Context, c command) error {
	c.ack = make(chan error, 1)
	select {
	case d.commands <- c:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case e := <-c.ack:
		return e
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (d *Dispatcher) Start(ctx context.Context) error {
	domains, err := d.store.Domains(ctx)
	if err != nil {
		return err
	}
	for _, v := range domains {
		d.ledger.Add(v)
	}
	var e error
	d.grants, e = d.store.Grants(ctx)
	if e != nil {
		return e
	}
	rs, e := d.store.Pending(ctx)
	if e != nil {
		return e
	}
	for _, r := range rs {
		if r.Kind == "batch" {
			d.add(&pending{request: r})
		}
	}
	d.healthy.Store(true)
	d.snapshot()
	for i := 0; i < d.cfg.Scheduler.MaxInflight; i++ {
		d.wg.Add(1)
		go d.worker(ctx)
	}
	go d.loop(ctx)
	return nil
}
func (d *Dispatcher) add(p *pending) {
	if _, ok := d.items[p.request.ID]; ok {
		return
	}
	d.items[p.request.ID] = p
	if p.request.State == domain.Queued {
		d.queue.Add(p.request)
	}
}
func (d *Dispatcher) fail(e error) {
	d.healthy.Store(false)
	slog.Error("scheduler halted: durable state unavailable", "error", e)
}
func (d *Dispatcher) loop(ctx context.Context) {
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	refresh := time.NewTicker(time.Second)
	defer refresh.Stop()
	for {
		select {
		case <-ctx.Done():
			d.healthy.Store(false)
			for _, p := range d.items {
				if p.cancel != nil {
					p.cancel()
				}
			}
			d.wg.Wait()
			return
		case c := <-d.commands:
			d.handle(ctx, c)
		case s := <-d.starts:
			p := d.items[s.id]
			if p == nil {
				s.ack <- errors.New("request_missing")
				continue
			}
			p.start = s.at
			p.attempt.StartAt = &s.at
			d.ledger.Start(p.attempt.ID, s.at)
			d.queue.Remove(p.request.ID, true)
			if p.request.Kind != "system" {
				d.resources.Commit(p.route)
			}
			p.request.Timing.QueueMS += domain.Millis(s.at.Sub(p.request.ReadyAt))
			if d.handoff == s.id {
				d.handoff = ""
			}
			// Sending intent is durable already. Acknowledge at the network boundary;
			// start telemetry persistence must not become part of upstream latency.
			s.ack <- nil
			if e := d.store.MarkStart(ctx, p.attempt); e != nil {
				d.fail(e)
				p.cancel()
			}

		case f := <-d.finishes:
			d.finish(ctx, f)
		case <-refresh.C:
			if e := d.store.LeaderAlive(ctx); e != nil {
				d.fail(e)
			}
			d.reconcileAsync(ctx)
			d.snapshot()
		case <-tick.C:
			if time.Now().After(d.nextMaintenance) {
				d.ready(ctx)
				d.nextMaintenance = time.Now().Add(25 * time.Millisecond)
			}
		}
		if d.healthy.Load() && d.handoff == "" && d.inflight < d.cfg.Scheduler.MaxInflight {
			d.dispatch(ctx)
		}
	}
}
func (d *Dispatcher) handle(ctx context.Context, c command) {
	var e error
	switch c.kind {
	case "reconciled":
		d.reconciling = false
		if c.err != nil {
			e = c.err
		} else {
			for _, r := range c.requests {
				if !d.retired[r.ID] && r.Kind == "batch" {
					d.add(&pending{request: r})
				}
			}
		}
		d.retired = nil
	case "drain":
		d.healthy.Store(false)
		for id, p := range d.items {
			if p.request.Kind != "batch" && p.cancel == nil {
				d.handle(ctx, command{kind: "cancel", id: id})
			}
		}
		d.snapshot()
	case "submit":
		if !d.Healthy() {
			e = errors.New("scheduler_unavailable")
		} else {
			d.add(&pending{request: c.request, body: c.body, sink: c.sink, done: c.done})
		}
	case "release_hold":
		d.releaseHold(c.id)
	case "quota_update":
		e = d.store.UpdateDomain(ctx, c.actor, c.domain, c.expected)
		if e == nil {
			c.domain.Version = c.expected + 1
			d.ledger.Reconfigure(c.domain)
		}
	case "resume":
		e = d.store.SetDomain(ctx, c.id, "", nil)
		if e == nil {
			d.ledger.Resume(c.id)
			d.snapshot()
		}
	case "cancel":
		if d.items[c.id] == nil {
			d.reconcile(ctx)
		}
		if p := d.items[c.id]; p != nil {
			p.request.CancelRequested = true
			if p.cancel != nil {
				old := p.request.Version
				p.request.Version++
				e = d.store.Save(ctx, p.request, old)
				p.cancel()
			} else {
				old := p.request.Version
				e = p.request.Transition(domain.Cancelled, time.Now())
				if e == nil {
					e = d.store.Save(ctx, p.request, old)
				}
				if e == nil {
					d.queue.Remove(c.id, false)
					d.deliver(p, upstream.Outcome{State: domain.Cancelled, ErrorCode: "cancelled"})
					delete(d.items, c.id)
				}
			}
		}
	case "refresh":
		domains, err := d.store.Domains(ctx)
		if err != nil {
			c.ack <- err
			return
		}
		for _, v := range domains {
			d.ledger.Add(v)
		}
		var gs []domain.Grant
		gs, e = d.store.Grants(ctx)
		if e == nil {
			d.grants = gs
			for _, g := range gs {
				if g.Status != "active" {
					for _, p := range d.items {
						if p.attempt.GrantID == g.ID && p.cancel != nil {
							p.request.CancelRequested = true
							p.cancel()
						}
					}
				}
			}
		}
	}
	if e != nil && c.kind != "submit" && !errors.Is(e, domain.ErrConflict) {
		d.fail(e)
	}
	if c.ack != nil {
		c.ack <- e
	}
}
func (d *Dispatcher) reconcile(ctx context.Context) {
	rs, e := d.store.Pending(ctx)
	if e != nil {
		d.fail(e)
		return
	}
	for _, r := range rs {
		if r.Kind == "batch" {
			d.add(&pending{request: r})
		}
	}
}
func (d *Dispatcher) ready(ctx context.Context) {
	now := time.Now()
	for attempt, h := range d.holds {
		if !now.Before(h.until) {
			d.releaseHold(attempt)
		}
	}
	for id, p := range d.items {
		r := &p.request
		if r.State == domain.Sending || r.State == domain.Leased {
			continue
		}
		if r.Kind == "sync" && r.State == domain.Queued && r.AttemptCount == 0 {
			if code, until := d.restriction(r, now); code != "" {
				d.rejectWaiting(ctx, p, now, code, until)
				continue
			}
		}
		queueExpired := r.Kind == "sync" && now.Sub(r.AcceptedAt) > d.cfg.Policy(r.Endpoint).QueueTimeout
		if !now.Before(r.Deadline) || queueExpired {
			old := r.Version
			if e := r.Transition(domain.Expired, now); e != nil {
				d.fail(e)
				continue
			}
			r.ErrorCode = "queue_timeout"
			if e := d.store.Save(ctx, *r, old); e != nil {
				d.fail(e)
				continue
			}
			d.queue.Remove(id, false)
			d.deliver(p, upstream.Outcome{State: domain.Expired, ErrorCode: "queue_timeout"})
			delete(d.items, id)
			continue
		}
		if r.State == domain.RetryWait && !now.Before(r.ReadyAt) {
			old := r.Version
			r.Transition(domain.Queued, now)
			if e := d.store.Save(ctx, *r, old); e != nil {
				d.fail(e)
				continue
			}
			d.queue.Add(*r)
		}
	}
}
func (d *Dispatcher) dispatch(ctx context.Context) {
	now := time.Now()
	candidates := d.queue.Candidates()
	for _, r := range candidates {
		d.scans++
		p := d.items[r.ID]
		if p == nil || p.request.State != domain.Queued {
			continue
		}
		r = p.request
		var eligible []int

		for i, g := range d.grants {
			if !d.eligible(r, g, now) {
				continue
			}
			eligible = append(eligible, i)
		}
		choice := d.resources.Choose(r.TenantID, d.grants, eligible, func(g domain.Grant) float64 {
			scarcity := 0.0
			seen := map[string]bool{}
			for _, other := range candidates {
				if other.TenantID == r.TenantID || seen[other.TenantID] || !d.eligible(other, g, now) {
					continue
				}
				seen[other.TenantID] = true
				if g.OwnerID == other.TenantID {
					return math.Inf(1)
				}
				alternatives := 0
				for _, gg := range d.grants {
					if gg.ID != g.ID && d.eligible(other, gg, now) {
						alternatives++
					}
				}
				scarcity += 1 / float64(1+alternatives)
			}
			return scarcity
		})
		best := choice.Index
		if best < 0 {
			continue
		}
		g := d.grants[best]
		body := p.body
		if r.Kind == "batch" {
			var e error
			body, e = d.store.Payload(ctx, r)
			if e != nil {
				d.fail(e)
				return
			}
		}
		a := domain.Attempt{ID: domain.NewID(), RequestID: r.ID, TenantID: r.TenantID, Ordinal: r.AttemptCount + 1, LeaseEpoch: r.LeaseEpoch + 1, GrantID: g.ID, GrantAlias: g.Alias, OwnerID: g.OwnerID, Domains: d.domains(r, g), PolicyVersion: g.Version, IntentAt: time.Now(), State: domain.Sending, Quality: "complete", ProcessEpoch: d.epoch}
		if e := d.ledger.Reserve(a.ID, a.Domains, r.ReservationTokens, now); e != nil {
			d.fail(e)
			return
		}
		if e := d.store.BeginSend(ctx, &r, a, r.ReservationTokens); e != nil {
			d.ledger.Release(a.ID)
			if errors.Is(e, domain.ErrPolicyChanged) {
				old := p.request.Version
				p.request.Transition(domain.Failed, time.Now())
				p.request.ErrorCode = "run_policy_changed"
				p.request.UpstreamOutcome = "not_started"
				if err := d.store.Save(ctx, p.request, old); err != nil {
					d.fail(err)
					return
				}
				d.queue.Remove(r.ID, false)
				d.deliver(p, upstream.Outcome{State: domain.Failed, ErrorCode: "run_policy_changed"})
				delete(d.items, r.ID)
				return
			}
			if errors.Is(e, domain.ErrConflict) {
				gs, err := d.store.Grants(ctx)
				if err != nil {
					d.fail(err)
				} else {
					d.grants = gs
				}
				return
			}
			d.fail(e)
			return
		}
		wctx, cancel := context.WithDeadline(ctx, r.Deadline)
		p.request = r
		p.attempt = a
		p.cancel = cancel
		d.occupy(a.ID, r.Endpoint, g.ID)
		d.inflight++
		d.handoff = r.ID
		p.route = choice
		select {
		case d.jobs <- work{r, a, g, body, p.sink, wctx}:
		case <-ctx.Done():
			cancel()
		}
		return
	}
}
func (d *Dispatcher) domains(r domain.Request, g domain.Grant) []string {
	ids := append([]string(nil), g.Domains...)
	if r.Mode == "benchmark" {
		id := "benchmark:" + r.RunID + ":" + r.MethodID
		ids = append(ids, id)
	}
	return ids
}
func (d *Dispatcher) worker(ctx context.Context) {
	defer d.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case w := <-d.jobs:
			var start time.Time
			out := d.executor.Execute(w.ctx, w.request, w.grant, w.body, w.sink, func(at time.Time) error {
				start = at
				s := started{w.request.ID, at, make(chan error, 1)}
				select {
				case d.starts <- s:
				case <-ctx.Done():
					return ctx.Err()
				}
				select {
				case e := <-s.ack:
					return e
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			end := time.Now()
			duration := 0.0
			if !start.IsZero() {
				duration = domain.Millis(end.Sub(start))
			}
			select {
			case d.finishes <- completed{w.request.ID, out, end, duration}:
			case <-ctx.Done():
				return
			}
		}
	}
}
func (d *Dispatcher) finish(ctx context.Context, f completed) {
	p := d.items[f.id]
	if p == nil {
		return
	}
	p.cancel()
	p.cancel = nil
	d.inflight--
	if d.handoff == f.id {
		d.handoff = ""
	}
	a := p.attempt
	a.EndAt = &f.end
	if a.StartAt != nil {
		a.DurationMS = &f.duration
	}
	a.State = f.out.State
	a.Status = f.out.Status
	a.ProviderCode = f.out.ProviderCode
	a.ProviderType = f.out.ProviderType
	a.RetryAfter = f.out.RetryAfter
	a.Usage = f.out.Usage
	a.TTFBMS = f.out.TTFBMS
	a.FirstOutputMS = f.out.FirstOutputMS
	a.OutputKind = f.out.OutputKind
	a.FailurePhase = f.out.FailurePhase
	a.DownstreamBlockedMS = f.out.BlockedMS
	a.BufferHighWatermark = f.out.BufferHigh
	if a.StartAt == nil {
		a.Quality = "missing"
	}
	r := p.request
	old := r.Version
	r.ErrorCode = f.out.ErrorCode
	r.UpstreamOutcome = string(f.out.State)
	r.DeliveryOutcome = f.out.Delivery
	r.Timing.FirstOutputMS = f.out.FirstOutputMS
	if a.DurationMS != nil {
		total := f.duration
		if r.Timing.UpstreamTotalMS != nil {
			total += *r.Timing.UpstreamTotalMS
		}
		r.Timing.UpstreamTotalMS = &total
	} else {
		r.Quality = "missing"
		r.Timing.UpstreamTotalMS = nil
	}
	if f.out.State == domain.Succeeded {
		r.Timing.UpstreamLatencyMS = a.DurationMS
	}
	if f.out.DisableGrant {
		for i, g := range d.grants {
			if g.ID == a.GrantID {
				g.Status = "paused"
				g.Reason = f.out.ErrorCode
				if e := d.store.UpdateGrant(ctx, "system", g, g.Version, false); e != nil {
					d.fail(e)
				}
				g.Version++
				d.grants[i] = g
			}
		}
	}
	if f.out.Freeze {
		for _, id := range a.Domains {
			if r.Mode == "benchmark" && id == "benchmark:"+r.RunID+":"+r.MethodID {
				continue
			}
			d.ledger.Freeze(id, f.out.ErrorCode)
			if e := d.store.SetDomain(ctx, id, f.out.ErrorCode, nil); e != nil {
				d.fail(e)
			}
		}
	}
	now := time.Now()
	retryAt := f.out.RetryAt
	if retryAt.IsZero() {
		retryAt = now.Add(time.Duration(rand.Float64() * float64(time.Second) * math.Pow(2, float64(a.Ordinal))))
	}
	if f.out.LimitDomain != "" && !f.out.Freeze {
		d.ledger.Cooldown(f.out.LimitDomain, retryAt)
		if e := d.store.SetDomain(ctx, f.out.LimitDomain, "", &retryAt); e != nil {
			d.fail(e)
		}
	}
	if f.out.Freeze || f.out.LimitDomain != "" || f.out.DisableGrant {
		d.snapshot()
	}
	keep := d.retryTimes[:0]
	for _, t := range d.retryTimes {
		if t.After(now.Add(-time.Minute)) {
			keep = append(keep, t)
		}
	}
	d.retryTimes = keep
	retry := f.out.SafeRetry && !r.CancelRequested && r.Mode == "throughput" && a.Ordinal < d.cfg.Scheduler.MaxAttempts && retryAt.Before(r.Deadline) && len(d.retryTimes) < d.cfg.Scheduler.RetryPerMinute && !f.out.Freeze
	next := f.out.State
	if retry {
		next = domain.RetryWait
		r.ReadyAt = retryAt
		r.PinnedGrant = a.GrantID
		r.Timing.RetryWaitMS += domain.Millis(retryAt.Sub(now))
		a.RetryReason = f.out.ErrorCode
		d.retryTimes = append(d.retryTimes, now)
	}
	if r.CancelRequested && !retry && f.out.State != domain.Succeeded {
		next = domain.Cancelled
	}
	if e := r.Transition(next, now); e != nil {
		d.fail(e)
		return
	}
	if next.Terminal() && r.Kind == "batch" {
		r.Timing.JobLatencyMS = domain.Ptr(domain.Millis(now.Sub(r.AcceptedAt)))
	}
	if e := d.store.CommitOutcome(ctx, r, a, old, f.out.Body); e != nil {
		d.fail(e)
		d.deliver(p, upstream.Outcome{State: domain.Unknown, ErrorCode: "outcome_commit_failed"})
		return
	}
	if until := d.cfg.HoldUntil(r, a); until.After(now) {
		d.ledger.Detach(a.ID)
		for _, id := range a.Domains {
			d.Hold(quota.Hold{AttemptID: a.ID, Domain: id, Until: until, GrantID: a.GrantID, Endpoint: r.Endpoint})
		}
	} else {
		delete(d.embeddings, a.ID)
		d.ledger.Release(a.ID)
	}
	d.queue.Remove(r.ID, false)
	p.request = r
	if retry {
		p.attempt = domain.Attempt{}
		return
	}
	d.deliver(p, f.out)
	delete(d.items, r.ID)
}
func (d *Dispatcher) deliver(p *pending, out upstream.Outcome) {
	if d.reconciling {
		d.retired[p.request.ID] = true
	}
	if p.done != nil {
		p.done <- Result{p.request, out}
		close(p.done)
	}
}
func (d *Dispatcher) snapshot() {
	state := "ready"
	reason, _ := d.restriction(nil, time.Now())
	switch reason {
	case "quota_frozen", "route_unavailable":
		state = "paused"
	case "quota_cooldown":
		state = "retry_wait"
	}
	if !d.Healthy() {
		state = "unavailable"
	}
	available := max(0, d.cfg.Scheduler.MaxInflight-d.inflight-len(d.holds))
	if state != "ready" {
		available = 0
	}
	d.status.Store(map[string]any{"status": state, "reason": reason, "queued": d.queue.Len(), "inflight": d.inflight, "max_inflight": d.cfg.Scheduler.MaxInflight, "worker_available": available, "held": len(d.holds), "embedding_slots_used": len(d.embeddings), "embedding_slots_max": d.cfg.Policy(config.EmbeddingsPath).MaxInflight, "scan_count": d.scans, "quota_domains": d.ledger.Status(time.Now()), "as_of": time.Now(), "policy_hash": d.cfg.Hash})
}

func (d *Dispatcher) ResumeDomain(ctx context.Context, id string) error {
	return d.send(ctx, command{kind: "resume", id: id})
}

func (d *Dispatcher) reconcileAsync(ctx context.Context) {
	if d.reconciling {
		return
	}
	d.reconciling = true
	d.retired = map[string]bool{}
	known := make(map[string]bool, len(d.items))
	for id := range d.items {
		known[id] = true
	}
	go func() {
		rs, e := d.store.Pending(ctx)
		fresh := make([]domain.Request, 0)
		for _, r := range rs {
			if !known[r.ID] {
				fresh = append(fresh, r)
			}
		}
		select {
		case d.commands <- command{kind: "reconciled", requests: fresh, err: e}:
		case <-ctx.Done():
		}
	}()
}

func (d *Dispatcher) ReleaseAttemptHold(ctx context.Context, id string) error {
	return d.send(ctx, command{kind: "release_hold", id: id})
}

func (d *Dispatcher) UpdateDomain(ctx context.Context, actor string, value quota.Domain, expected int64) error {
	return d.send(ctx, command{kind: "quota_update", domain: value, expected: expected, actor: actor})
}

// Drain stops issuing permits, ends queued synchronous waiters, and gives active
// attempts a bounded opportunity to persist their outcomes. Durable batches remain queued.
func (d *Dispatcher) Drain(ctx context.Context) error {
	if e := d.send(ctx, command{kind: "drain"}); e != nil {
		return e
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if count, ok := d.Status()["inflight"].(int); ok && count == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
