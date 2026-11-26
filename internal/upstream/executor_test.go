package upstream

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/config"
	"github.com/Qingbolan/SoCPool/internal/domain"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSSEMultilineCRLFAndComments(t *testing.T) {
	reader := bufio.NewReaderSize(strings.NewReader(": ping\r\nevent: delta\r\ndata: first\r\ndata: second\r\n\r\n"), 128)
	f, e := ReadFrame(reader, 128)
	if e != nil || string(f.Data) != "first\nsecond" || f.Event != "delta" {
		t.Fatal(f, e)
	}
	if _, e = ReadFrame(reader, 128); e != io.EOF {
		t.Fatal(e)
	}
	if _, e = ReadFrame(bufio.NewReader(strings.NewReader("data: partial")), 128); e != io.ErrUnexpectedEOF {
		t.Fatal("unterminated frame accepted", e)
	}
}
func TestRetryAfterBothForms(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, v := range []string{"7", now.Add(7 * time.Second).Format(http.TimeFormat)} {
		at, ok := RetryAfter(v, now)
		if !ok || at.Sub(now) != 7*time.Second {
			t.Fatal(v, at)
		}
	}
}

type sink struct {
	bytes.Buffer
	opened bool
}

func (s *sink) Open(_ int, _ string) error { s.opened = true; return nil }
func (s *sink) Write(p []byte) error       { _, e := s.Buffer.Write(p); return e }
func TestPartialStreamAndUsage(t *testing.T) {
	for _, complete := range []bool{false, true} {
		t.Run(map[bool]string{true: "complete", false: "partial"}[complete], func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Idempotency-Key") != "" {
					t.Error("local idempotency key forwarded")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n")
				io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
				if complete {
					io.WriteString(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n")
				}
			}))
			defer srv.Close()
			c := &config.Config{SecretEnv: map[string]string{"mock": "UPSTREAM_TEST_SECRET"}}
			c.Scheduler.MaxInflight = 1
			c.Scheduler.AttemptTimeout = time.Second
			c.Limits.IOTimeout = time.Second
			c.Limits.ResponseBytes = 1024
			c.Limits.SSEEventBytes = 1024
			t.Setenv("UPSTREAM_TEST_SECRET", "fixture")
			e := New(c)
			defer e.Close()
			s := &sink{}
			out := e.Execute(context.Background(), domain.Request{Endpoint: "/v1/chat/completions", Stream: true}, domain.Grant{BaseURL: srv.URL, SecretRef: "mock"}, []byte(`{}`), s, func(time.Time) error { return nil })
			expected := domain.Partial
			if complete {
				expected = domain.Succeeded
				if out.Usage.Input == nil || *out.Usage.Input != 2 {
					t.Fatal(out)
				}
			}
			if out.State != expected || out.FirstOutputMS == nil || !s.opened {
				t.Fatal(out)
			}
		})
	}
}

func TestToolArgumentCompletionAndBound(t *testing.T) {
	stream := NewToolStream(64)
	for _, delta := range []string{`{"value":`, `4}`} {
		b := []byte(fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":%q}}]}}]}`, delta))
		if e := stream.Observe(Frame{Data: b}); e != nil {
			t.Fatal(e)
		}
	}
	if !stream.Complete() {
		t.Fatal("valid fragmented arguments rejected")
	}
	partial := NewToolStream(64)
	if e := partial.Observe(Frame{Data: []byte(`{"type":"response.function_call_arguments.delta","item_id":"call","delta":"{"}`)}); e != nil || partial.Complete() {
		t.Fatal("partial arguments accepted", e)
	}
	bounded := NewToolStream(1)
	if e := bounded.Observe(Frame{Data: []byte(`{"type":"response.function_call_arguments.delta","item_id":"call","delta":"{}"}`)}); e == nil {
		t.Fatal("tool argument bound exceeded")
	}
}

type lastWriteFailure struct{ sink }

func (s *lastWriteFailure) Write(b []byte) error {
	if bytes.Contains(b, []byte("[DONE]")) {
		return io.ErrClosedPipe
	}
	return s.sink.Write(b)
}
func TestUpstreamCompletionIsSeparateFromDownstreamDelivery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	c := &config.Config{SecretEnv: map[string]string{"test": "UPSTREAM_TEST_SECRET"}}
	c.Scheduler.MaxInflight = 1
	c.Scheduler.AttemptTimeout = time.Second
	c.Limits.IOTimeout = time.Second
	c.Limits.SSEEventBytes = 1024
	c.Limits.ResponseBytes = 1024
	t.Setenv("UPSTREAM_TEST_SECRET", "fixture")
	executor := New(c)
	defer executor.Close()
	out := executor.Execute(context.Background(), domain.Request{Endpoint: "/v1/chat/completions", Stream: true}, domain.Grant{BaseURL: server.URL, SecretRef: "test"}, []byte(`{}`), &lastWriteFailure{}, func(time.Time) error { return nil })
	if out.State != domain.Succeeded || out.Delivery != "failed" || out.FirstOutputMS != nil {
		t.Fatal("role-only completion or failed delivery was misclassified", out)
	}
}
