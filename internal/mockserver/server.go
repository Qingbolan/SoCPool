// Package mockserver is a deterministic upstream fixture. Its control plane is never mounted in the gateway.
package mockserver

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"sync"
	"time"
)

type Fixture struct {
	EnforceLimits     bool   `json:"enforce_limits"`
	HeaderDelayMS     int    `json:"header_delay"`
	FirstTextDelayMS  int    `json:"first_text_delay"`
	InterChunkDelayMS int    `json:"inter_chunk_delay"`
	ChunkCount        int    `json:"chunk_count"`
	UsagePresent      bool   `json:"usage_present"`
	ErrorAt           int    `json:"error_at"`
	Status            int    `json:"status"`
	RateDomain        string `json:"rate_domain"`
	RetryAfter        string `json:"retry_after"`
	Tool              bool   `json:"tool"`
	Fragment          bool   `json:"fragment"`
	Seed              int64  `json:"seed"`
}
type Server struct {
	mu        sync.Mutex
	fixture   Fixture
	truth     io.Writer
	sequence  int64
	resources map[string]string
	next      map[string]time.Time
}

func New(truth io.Writer) *Server {
	return &Server{fixture: Fixture{HeaderDelayMS: 100, ChunkCount: 4, UsagePresent: true, ErrorAt: -1, Seed: 1}, truth: truth}
}
func (s *Server) record(id int64, event, resource string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = json.NewEncoder(s.truth).Encode(map[string]any{"sequence": id, "event": event, "resource_domain": resource, "at": time.Now().UTC()})
}
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /livez", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	m.HandleFunc("PUT /__control", func(w http.ResponseWriter, r *http.Request) {
		var f Fixture
		if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&f) != nil || f.HeaderDelayMS < 0 || f.HeaderDelayMS > 120000 || f.ChunkCount < 0 || f.ChunkCount > 10000 {
			http.Error(w, "invalid fixture", 400)
			return
		}
		s.mu.Lock()
		s.fixture = f
		s.mu.Unlock()
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /__control", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		f := s.fixture
		s.mu.Unlock()
		json.NewEncoder(w).Encode(f)
	})
	m.HandleFunc("GET /v1/models", s.infer)
	for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/embeddings"} {
		m.HandleFunc("POST "+path, s.infer)
	}
	return m
}
func (s *Server) infer(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	f := s.fixture
	s.sequence++
	id := s.sequence
	resource := ""
	denied := ""
	now := time.Now()
	if len(s.resources) > 0 {
		resource = s.resources[r.Header.Get("Authorization")]
		if resource == "" {
			denied = "unauthorized"
		} else if f.EnforceLimits {
			for _, domain := range []string{"mock-project", resource} {
				if now.Before(s.next[domain]) {
					denied = domain
					break
				}
			}
			if denied == "" {
				s.next["mock-project"] = now.Add(time.Second / 16)
				s.next[resource] = now.Add(time.Second / 4)
			}
		}
	}
	s.mu.Unlock()
	record := func(event string) { s.record(id, event, resource) }
	record("received")
	defer record("closed")
	if denied != "" {
		w.Header().Set("Content-Type", "application/json")
		if denied == "unauthorized" {
			w.WriteHeader(401)
		} else {
			w.Header().Set("X-RateLimit-Domain", denied)
			w.Header().Set("X-RateLimit-Reason", "rate")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
		}
		io.WriteString(w, `{"error":{"code":"mock_quota","message":"Mock resource constraint"}}`)
		return
	}

	var in struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	if r.Method != http.MethodGet && json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&in) != nil {
		http.Error(w, "invalid json", 400)
		return
	}
	wait := func(ms int) bool {
		timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
			return true
		case <-r.Context().Done():
			return false
		}
	}
	if !wait(f.HeaderDelayMS) {
		return
	}
	if f.Status >= 400 {
		w.Header().Set("Content-Type", "application/json")
		if f.Status == 429 {
			w.Header().Set("X-RateLimit-Domain", f.RateDomain)
			w.Header().Set("X-RateLimit-Reason", "rate")
			w.Header().Set("Retry-After", f.RetryAfter)
		}
		w.WriteHeader(f.Status)
		fmt.Fprint(w, `{"error":{"code":"fixture_error","message":"Synthetic failure"}}`)
		return
	}
	if r.URL.Path == "/v1/models" {
		w.Header().Set("Content-Type", "application/json")
		record("headers")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{map[string]any{"id": "mock-chat", "object": "model"}, map[string]any{"id": "mock-embedding", "object": "model"}}})
		record("body")
		return
	}
	usage := map[string]int{"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20}
	responseUsage := map[string]int{"input_tokens": 12, "output_tokens": 8, "total_tokens": 20}
	if !in.Stream {
		w.Header().Set("Content-Type", "application/json")
		var out map[string]any
		switch r.URL.Path {
		case "/v1/embeddings":
			out = map[string]any{"object": "list", "model": in.Model, "data": []any{map[string]any{"object": "embedding", "index": 0, "embedding": []float64{.12, -.3, .44, .51}}}}
		case "/v1/responses":
			out = map[string]any{"id": fmt.Sprintf("resp_%d", id), "object": "response", "created_at": time.Now().Unix(), "model": in.Model, "status": "completed", "output": []any{map[string]any{"type": "message", "role": "assistant", "id": "msg_mock", "status": "completed", "content": []any{map[string]any{"type": "output_text", "text": "4", "annotations": []any{}}}}}}
		default:
			out = map[string]any{"id": fmt.Sprintf("chatcmpl-%d", id), "object": "chat.completion", "created": time.Now().Unix(), "model": in.Model, "choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "4"}, "finish_reason": "stop"}}}
		}
		if f.UsagePresent {
			out["usage"] = usage
			if r.URL.Path == "/v1/responses" {
				out["usage"] = responseUsage
			}
		}
		record("headers")
		json.NewEncoder(w).Encode(out)
		record("body")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	record("headers")
	send := func(value any) bool {
		b, _ := json.Marshal(value)
		frame := "data: " + string(b) + "\r\n\r\n"
		if f.Fragment {
			for start := 0; start < len(frame); start += 3 {
				end := start + 3
				if end > len(frame) {
					end = len(frame)
				}
				if _, e := io.WriteString(w, frame[start:end]); e != nil {
					return false
				}
				if rc.Flush() != nil {
					return false
				}
			}
		} else {
			if _, e := io.WriteString(w, frame); e != nil {
				return false
			}
			if rc.Flush() != nil {
				return false
			}
		}
		record("frame")
		return true
	}
	if r.URL.Path == "/v1/chat/completions" {
		if !send(map[string]any{"id": fmt.Sprint(id), "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": map[string]string{"role": "assistant", "content": ""}}}}) {
			return
		}
	}
	if !wait(f.FirstTextDelayMS) {
		return
	}
	for i := 0; i < f.ChunkCount; i++ {
		if f.ErrorAt == i {
			return
		}
		if i > 0 && !wait(f.InterChunkDelayMS) {
			return
		}
		if r.URL.Path == "/v1/responses" {
			if !send(map[string]any{"type": "response.output_text.delta", "delta": []string{"A ", "shared ", "pool. ", "4"}[i%4]}) {
				return
			}
		} else {
			delta := map[string]any{"content": []string{"A ", "shared ", "pool. ", "4"}[i%4]}
			if f.Tool {
				delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call_mock", "type": "function", "function": map[string]any{"name": "calculate", "arguments": `{"value":4}`[i*11/f.ChunkCount : (i+1)*11/f.ChunkCount]}}}}
			}
			if !send(map[string]any{"id": fmt.Sprintf("chatcmpl-%d", id), "object": "chat.completion.chunk", "created": time.Now().Unix(), "model": in.Model, "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}}}) {
				return
			}
		}
	}
	if r.URL.Path == "/v1/responses" {
		response := map[string]any{"status": "completed"}
		if f.UsagePresent {
			response["usage"] = responseUsage
		}
		send(map[string]any{"type": "response.completed", "response": response})
	} else {
		if f.UsagePresent {
			send(map[string]any{"choices": []any{}, "usage": usage})
		}
		io.WriteString(w, "data: [DONE]\n\n")
		_ = rc.Flush()
		record("terminal")
	}
}

func (s *Server) WithResources(resources map[string]string) *Server {
	s.resources = resources
	s.next = map[string]time.Time{}
	return s
}
