package upstream

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
)

var errIdleTimeout = errors.New("upstream idle timeout")

type Sink interface {
	Open(int, string) error
	Write([]byte) error
}
type Outcome struct {
	State         domain.State
	Status        int
	ProviderCode  json.RawMessage
	ProviderType  string
	RetryAfter    string
	Body          []byte
	Usage         domain.Usage
	TTFBMS        *float64
	FirstOutputMS *float64
	OutputKind    string
	FailurePhase  string
	ErrorCode     string
	SafeRetry     bool
	RetryAt       time.Time
	LimitDomain   string
	Freeze        bool
	DisableGrant  bool
	Delivery      string
	BlockedMS     float64
	BufferHigh    int
}
type Executor struct {
	client     *http.Client
	embeddings *http.Client
	cfg        *config.Config
}

func newClient(policy config.EndpointPolicy) *http.Client {
	tr := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: policy.IOTimeout,
		MaxConnsPerHost:       policy.MaxInflight,
		MaxIdleConns:          policy.MaxInflight,
		MaxIdleConnsPerHost:   policy.MaxInflight,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func New(c *config.Config) *Executor {
	e := &Executor{cfg: c, client: newClient(c.Policy(""))}
	if c.Embeddings != nil {
		e.embeddings = newClient(*c.Embeddings)
	}
	return e
}
func (e *Executor) Close() {
	e.client.CloseIdleConnections()
	if e.embeddings != nil {
		e.embeddings.CloseIdleConnections()
	}
}

func RetryAfter(v string, now time.Time) (time.Time, bool) {
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 && n < 86400*366 {
		return now.Add(time.Duration(n) * time.Second), true
	}
	if t, err := http.ParseTime(v); err == nil {
		if t.Before(now) {
			t = now
		}
		return t, true
	}
	return time.Time{}, false
}
func (e *Executor) Execute(ctx context.Context, r domain.Request, g domain.Grant, body []byte, sink Sink, start func(time.Time) error) (out Outcome) {
	out = Outcome{State: domain.Unknown, Delivery: "not_started"}
	secret, err := e.cfg.Secret(g.SecretRef)
	if err != nil {
		out.State = domain.Failed
		out.ErrorCode = "secret_unavailable"
		out.FailurePhase = "before_send"
		return
	}
	policy := e.cfg.Policy(r.Endpoint)
	client := e.client
	if r.Endpoint == config.EmbeddingsPath && e.embeddings != nil {
		client = e.embeddings
	}
	ctx, cancel := context.WithTimeout(ctx, policy.AttemptTimeout)
	defer cancel()
	ctx, stopIdle := context.WithCancelCause(ctx)
	defer stopIdle(nil)
	method := http.MethodPost
	var input io.Reader = bytes.NewReader(body)
	if r.Kind == "system" && r.Endpoint == "/v1/models" {
		method = http.MethodGet
		input = nil
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(g.BaseURL, "/")+r.Endpoint, input)
	if err != nil {
		out.State = domain.Failed
		out.ErrorCode = "invalid_target"
		return
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if r.Stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	var mu sync.Mutex
	var first *float64
	var wrote bool
	begin := time.Now()
	trace := &httptrace.ClientTrace{GotFirstResponseByte: func() {
		mu.Lock()
		if first == nil {
			first = domain.Ptr(domain.Millis(time.Since(begin)))
		}
		mu.Unlock()
	}, WroteRequest: func(httptrace.WroteRequestInfo) { mu.Lock(); wrote = true; mu.Unlock() }}
	req = req.WithContext(httptrace.WithClientTrace(ctx, trace))
	begin = time.Now()
	if err = start(begin); err != nil {
		out.State = domain.Unknown
		out.ErrorCode = "start_not_committed"
		return
	}
	defer func() { mu.Lock(); out.TTFBMS = first; mu.Unlock() }()
	resp, err := client.Do(req)
	if err != nil {
		mu.Lock()
		sent := wrote
		mu.Unlock()
		var dns *net.DNSError
		var op *net.OpError
		provablyUnsent := !sent && (errors.As(err, &dns) || (errors.As(err, &op) && op.Op == "dial"))
		out.SafeRetry = provablyUnsent
		out.FailurePhase = "transport"
		out.ErrorCode = "upstream_transport_error"
		var timeout net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
			out.ErrorCode = "upstream_timeout"
		}
		if provablyUnsent {
			out.State = domain.Failed
		}
		return
	}
	defer resp.Body.Close()
	out.Status = resp.StatusCode
	idle := time.AfterFunc(policy.IOTimeout, func() { stopIdle(errIdleTimeout) })
	defer idle.Stop()
	reader := &idleReader{r: resp.Body, t: idle, d: policy.IOTimeout}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(reader, 8192))
		out.httpFailure(e.cfg.Profile, g, resp.Header, raw, secret, time.Now())
		return
	}
	if !r.Stream {
		b, er := io.ReadAll(io.LimitReader(reader, e.cfg.Limits.ResponseBytes+1))
		if er != nil {
			out.ErrorCode = "incomplete_body"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(context.Cause(ctx), errIdleTimeout) {
				out.ErrorCode = "upstream_timeout"
			}
			out.FailurePhase = "body"
			return
		}
		if int64(len(b)) > e.cfg.Limits.ResponseBytes {
			out.State = domain.Failed
			out.ErrorCode = "response_too_large"
			return
		}
		var value map[string]json.RawMessage
		if json.Unmarshal(b, &value) != nil {
			out.State = domain.Failed
			out.ErrorCode = "invalid_upstream_json"
			return
		}
		if _, bad := value["error"]; bad {
			out.State = domain.Failed
			out.ErrorCode = "upstream_error_object"
			out.readError(b, secret)
			return
		}
		required := "choices"
		if r.Endpoint == "/v1/embeddings" || r.Endpoint == "/v1/models" {
			required = "data"
		}
		if r.Endpoint == "/v1/responses" {
			required = "output"
		}
		if _, ok := value[required]; !ok {
			out.State = domain.Failed
			out.ErrorCode = "invalid_upstream_shape"
			return
		}
		out.Usage = usage(value["usage"])
		out.State = domain.Succeeded
		out.Body = b
		return
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		out.State = domain.Failed
		out.ErrorCode = "invalid_stream_content_type"
		return
	}
	if sink == nil {
		out.State = domain.Failed
		out.ErrorCode = "stream_sink_missing"
		return
	}
	if err = sink.Open(resp.StatusCode, "text/event-stream"); err != nil {
		out.State = domain.Partial
		out.Delivery = "failed"
		out.ErrorCode = "downstream_disconnected"
		return
	}
	out.Delivery = "partial"
	type readResult struct {
		frame Frame
		err   error
	}
	frames := make(chan readResult, 1)
	done := make(chan struct{})
	defer func() { cancel(); resp.Body.Close(); <-done }()
	go func() {
		defer close(done)
		defer close(frames)
		br := bufio.NewReaderSize(reader, e.cfg.Limits.SSEEventBytes)
		for {
			f, err := ReadFrame(br, e.cfg.Limits.SSEEventBytes)
			select {
			case frames <- readResult{f, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	terminal := false
	toolStream := NewToolStream(e.cfg.Limits.ResponseBytes)
	for item := range frames {
		if item.err != nil {
			if terminal && errors.Is(item.err, io.EOF) {
				out.State = domain.Succeeded
				out.Delivery = "complete"
				return
			}
			out.State = domain.Partial
			out.ErrorCode = "incomplete_stream"
			out.FailurePhase = "stream"
			return
		}
		f := item.frame
		if err := toolStream.Observe(f); err != nil {
			out.State = domain.Partial
			out.ErrorCode = "tool_arguments_too_large"
			out.FailurePhase = "stream"
			return
		}
		if len(f.Raw) > out.BufferHigh {
			out.BufferHigh = len(f.Raw)
		}
		text, kind, end, u, streamErr := inspect(f, r.Endpoint)
		if streamErr {
			out.State = domain.Partial
			out.ErrorCode = "upstream_stream_error"
			out.readError(f.Data, secret)
			out.FailurePhase = "stream"
			return
		}
		if u.Source != "" {
			out.Usage = u
		}
		if text != "" && out.FirstOutputMS == nil {
			out.FirstOutputMS = domain.Ptr(domain.Millis(time.Since(begin)))
			out.OutputKind = kind
		}
		if end {
			if !toolStream.Complete() {
				out.State = domain.Partial
				out.ErrorCode = "incomplete_tool_arguments"
				out.FailurePhase = "stream"
				return
			}
			terminal = true
		}
		at := time.Now()
		err = sink.Write(f.Raw)
		out.BlockedMS += domain.Millis(time.Since(at))
		if err != nil {
			out.State = domain.Partial
			if terminal {
				out.State = domain.Succeeded
			}
			out.Delivery = "failed"
			out.ErrorCode = "downstream_write_failed"
			return
		}
		if terminal {
			out.State = domain.Succeeded
			out.Delivery = "complete"
			return
		}
	}
	out.State = domain.Partial
	out.ErrorCode = "missing_terminal_event"
	return
}

type idleReader struct {
	r io.Reader
	t *time.Timer
	d time.Duration
}

func (r *idleReader) Read(p []byte) (int, error) {
	n, e := r.r.Read(p)
	if n > 0 {
		r.t.Reset(r.d)
	}
	return n, e
}
func usage(b []byte) domain.Usage {
	var v struct {
		Prompt     *int64 `json:"prompt_tokens"`
		Completion *int64 `json:"completion_tokens"`
		Input      *int64 `json:"input_tokens"`
		Output     *int64 `json:"output_tokens"`
		Details    struct {
			Cached *int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	}
	if len(b) == 0 || string(b) == "null" || json.Unmarshal(b, &v) != nil {
		return domain.Usage{}
	}
	if v.Input == nil {
		v.Input = v.Prompt
	}
	if v.Output == nil {
		v.Output = v.Completion
	}
	source := ""
	if v.Input != nil || v.Output != nil {
		source = "provider"
	}
	return domain.Usage{Input: v.Input, Output: v.Output, Cached: v.Details.Cached, Source: source}
}
func inspect(f Frame, endpoint string) (string, string, bool, domain.Usage, bool) {
	if strings.TrimSpace(string(f.Data)) == "[DONE]" {
		return "", "", endpoint == "/v1/chat/completions", domain.Usage{}, false
	}
	var v struct {
		Type     string          `json:"type"`
		Delta    string          `json:"delta"`
		Error    json.RawMessage `json:"error"`
		Usage    json.RawMessage `json:"usage"`
		Response struct {
			Usage json.RawMessage `json:"usage"`
		} `json:"response"`
		Choices []struct {
			Delta struct {
				Content   string `json:"content"`
				Reasoning string `json:"reasoning_content"`
				ToolCalls []struct {
					Function struct {
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if len(f.Data) == 0 {
		return "", "", false, domain.Usage{}, false
	}
	if json.Unmarshal(f.Data, &v) != nil {
		return "", "", false, domain.Usage{}, true
	}
	u := usage(v.Usage)
	if u.Source == "" {
		u = usage(v.Response.Usage)
	}
	if len(v.Error) > 0 || v.Type == "error" || v.Type == "response.failed" || v.Type == "response.incomplete" {
		return "", "", false, u, true
	}
	if v.Type == "response.completed" {
		return "", "", true, u, false
	}
	if v.Type == "response.output_text.delta" {
		return v.Delta, "text", false, u, false
	}
	if v.Type == "response.function_call_arguments.delta" {
		return v.Delta, "tool_arguments", false, u, false
	}
	for _, c := range v.Choices {
		if c.Delta.Content != "" {
			return c.Delta.Content, "text", false, u, false
		}
		if c.Delta.Reasoning != "" {
			return c.Delta.Reasoning, "reasoning", false, u, false
		}
		for _, t := range c.Delta.ToolCalls {
			if t.Function.Arguments != "" {
				return t.Function.Arguments, "tool_arguments", false, u, false
			}
		}
	}
	return "", "", false, u, false
}
