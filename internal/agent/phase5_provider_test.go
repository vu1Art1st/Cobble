package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/norma/llm"

	"cobble/internal/blackboard"
)

func p5SetModelKey(t *testing.T) {
	t.Helper()
	t.Setenv("P5_MODEL_KEY", "test-model-key")
}

func p5AddProfile(t *testing.T, e *Engine, id, baseURL, model string, mutate func(*blackboard.AgentModelProfile)) {
	t.Helper()
	row := blackboard.AgentModelProfile{
		ID: id, Name: id, Format: "openai", BaseURL: baseURL, Model: model,
		SecretName: "env:P5_MODEL_KEY", Enabled: true, PoolEnabled: true,
		ContextWindow: 131072, MaxTokens: 512, RequestTimeoutMS: 5000,
		MaxRetries: 3, RetryIntervalMS: 1, Priority: 100, CacheEnabled: true,
	}
	if mutate != nil {
		mutate(&row)
	}
	if err := e.board.UpsertAgentModelProfile(row); err != nil {
		t.Fatalf("upsert profile %s: %v", id, err)
	}
}

func p5OpenAIComplete(w http.ResponseWriter, content string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "chatcmpl-test",
		"choices": []map[string]any{{
			"index": 0, "message": map[string]any{"role": "assistant", "content": content}, "finish_reason": "stop",
		}},
		"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "prompt_tokens_details": map[string]any{"cached_tokens": 3}},
	})
}

func p5SSE(w http.ResponseWriter, frames ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	flusher, _ := w.(http.Flusher)
	for _, frame := range frames {
		fmt.Fprintf(w, "data: %s\n\n", frame)
		if flusher != nil {
			flusher.Flush()
		}
	}
}

func TestPhase5ModelPoolFailoverHealthAndRecovery(t *testing.T) {
	p5SetModelKey(t)
	e, _ := phase3EngineWithSecrets(t, nil)
	now := time.Now()
	e.now = func() time.Time { return now }
	var callsA, callsB atomic.Int32
	serverA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callsA.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid api key"}}`)
	}))
	defer serverA.Close()
	serverB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callsB.Add(1)
		p5OpenAIComplete(w, "from-B")
	}))
	defer serverB.Close()
	p5AddProfile(t, e, "pa", serverA.URL+"/v1", "model-a", nil)
	p5AddProfile(t, e, "pb", serverB.URL+"/v1", "model-b", func(p *blackboard.AgentModelProfile) { p.Priority = 200 })

	sess, err := e.CreateSession("failover", "pa")
	if err != nil {
		t.Fatal(err)
	}
	provider, info, err := e.ProviderPoolFor(sess.ID, "run", "turn", e.EffectiveModelProfileID(sess, e.roleFor(sess)))
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != "pa" {
		t.Fatalf("effective profile = %s, want pa", info.ID)
	}
	msg, stop, usage, err := provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("hi")}})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if msg.Text() != "from-B" || stop != "end_turn" || usage.InputTokens != 10 || usage.CacheReadTokens != 3 {
		t.Fatalf("unexpected response: %q stop=%q usage=%+v", msg.Text(), stop, usage)
	}
	if callsA.Load() != 1 || callsB.Load() != 1 {
		t.Fatalf("calls A=%d B=%d, want 1/1", callsA.Load(), callsB.Load())
	}
	healthA, ok, err := e.board.GetAgentModelHealth("pa")
	if err != nil || !ok || healthA.State != "hard" || !healthA.HardFailure || healthA.LastErrorClass != "auth" || healthA.CooldownUntil <= now.Unix() {
		t.Fatalf("hard health: %+v ok=%v err=%v", healthA, ok, err)
	}
	healthB, ok, _ := e.board.GetAgentModelHealth("pb")
	if !ok || healthB.State != "healthy" {
		t.Fatalf("healthy B: %+v ok=%v", healthB, ok)
	}
	usages, err := e.board.ListAgentModelUsage("", 10)
	if err != nil || len(usages) < 2 {
		t.Fatalf("usage rows: %+v err=%v", usages, err)
	}
	var sawTransfer bool
	for _, u := range usages {
		if u.ProfileID == "pb" && u.TransferredFrom == "pa" && u.Status == "ok" {
			sawTransfer = true
		}
	}
	if !sawTransfer {
		t.Fatalf("failover usage missing transferred_from: %+v", usages)
	}
	// Second request skips the hard-cooling profile A entirely.
	provider, _, err = e.ProviderPoolFor(sess.ID, "run", "turn", "pa")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("again")}}); err != nil {
		t.Fatalf("second complete: %v", err)
	}
	if callsA.Load() != 1 {
		t.Fatalf("cooling profile A was retried (calls=%d)", callsA.Load())
	}
	// After the cooldown the half-open probe reaches A again; reset endpoint path
	// is covered by the API test, here verify cooldown expiry allows probing.
	now = now.Add(31 * time.Minute)
	provider, _, _ = e.ProviderPoolFor(sess.ID, "run", "turn", "pa")
	if _, _, _, err := provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("probe")}}); err != nil {
		t.Fatal(err)
	}
	if callsA.Load() != 2 {
		t.Fatalf("profile A was not probed after cooldown: calls=%d", callsA.Load())
	}
}

func TestPhase5SoftBreakerQuotaRetryAndNoProfile(t *testing.T) {
	p5SetModelKey(t)
	e, _ := phase3EngineWithSecrets(t, nil)
	now := time.Now()
	e.now = func() time.Time { return now }
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n <= 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"message":"overloaded"}}`)
			return
		}
		p5OpenAIComplete(w, "recovered")
	}))
	defer server.Close()
	p5AddProfile(t, e, "soft", server.URL+"/v1", "model-soft", func(p *blackboard.AgentModelProfile) { p.MaxRetries = 5 })
	provider, _, err := e.ProviderPoolFor("", "r", "t", "soft")
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("hi")}})
	if err == nil {
		t.Fatalf("expected all profiles failed")
	}
	if calls.Load() != 3 {
		t.Fatalf("soft breaker calls=%d, want 3 (trip after 3, no retry after trip)", calls.Load())
	}
	health, ok, _ := e.board.GetAgentModelHealth("soft")
	if !ok || health.State != "cooling" || health.ConsecutiveFailures != 3 || health.CooldownUntil <= now.Unix() {
		t.Fatalf("soft health: %+v", health)
	}
	// All cooling -> explicit no-available error and no upstream call.
	_, _, _, err = provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("hi")}})
	if !errors.Is(err, ErrNoAvailableModel) || calls.Load() != 3 {
		t.Fatalf("cooling error=%v calls=%d", err, calls.Load())
	}
	// After cooldown, the same profile recovers and resets consecutive failures.
	now = now.Add(2 * time.Minute)
	_, _, _, err = provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("hi")}})
	if err != nil {
		t.Fatalf("recovery: %v", err)
	}
	health, _, _ = e.board.GetAgentModelHealth("soft")
	if health.State != "healthy" || health.ConsecutiveFailures != 0 || health.HardFailure {
		t.Fatalf("health not reset: %+v", health)
	}

	// 429 + quota text is normalized to a hard quota failure and not retried.
	quotaCalls := atomic.Int32{}
	quotaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		quotaCalls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"insufficient_quota"}}`)
	}))
	defer quotaServer.Close()
	eQuota, _ := phase3EngineWithSecrets(t, nil)
	p5AddProfile(t, eQuota, "quota", quotaServer.URL+"/v1", "model-q", func(p *blackboard.AgentModelProfile) { p.MaxRetries = 3; p.Priority = 500 })
	qProvider, _, err := eQuota.ProviderPoolFor("", "r", "t", "quota")
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = qProvider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("hi")}})
	if err == nil || quotaCalls.Load() != 1 {
		t.Fatalf("quota: err=%v calls=%d", err, quotaCalls.Load())
	}
	qh, _, _ := eQuota.board.GetAgentModelHealth("quota")
	if qh.LastErrorClass != "quota" || !qh.HardFailure || qh.State != "hard" {
		t.Fatalf("quota health: %+v", qh)
	}

	// A fresh engine with no DB profiles and no env key reports no model.
	e2 := testEngine(t, func(c *Config) { c.EnableFake = false; c.ModelAPIKey = ""; c.ModelBaseURL = "" })
	if _, _, err := e2.ProviderPoolFor("", "r", "t", "default"); !errors.Is(err, ErrModelNotConfigured) && !errors.Is(err, ErrNoAvailableModel) {
		t.Fatalf("unexpected no-model error: %v", err)
	}
}

func TestPhase5RetryBackoffLimitStreamSafeWindowAndNoReplay(t *testing.T) {
	p5SetModelKey(t)
	e, _ := phase3EngineWithSecrets(t, nil)
	// Retry until success (3 attempts).
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n < 3 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":{"message":"upstream"}}`)
			return
		}
		p5OpenAIComplete(w, "third-time")
	}))
	defer server.Close()
	p5AddProfile(t, e, "retry", server.URL+"/v1", "m", func(p *blackboard.AgentModelProfile) { p.MaxRetries = 2 })
	provider, _, err := e.ProviderPoolFor("", "r", "t", "retry")
	if err != nil {
		t.Fatal(err)
	}
	msg, _, _, err := provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("hi")}})
	if err != nil || msg.Text() != "third-time" || calls.Load() != 3 {
		t.Fatalf("retry result=%q calls=%d err=%v", msg.Text(), calls.Load(), err)
	}

	// Stream: pre-yield failure retries safely; committed output never replays.
	var streamA atomic.Int32
	var streamB atomic.Int32
	streamServerA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := streamA.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":{"message":"upstream"}}`)
			return
		}
		// Emit text then close without finish_reason -> post-output interruption.
		p5SSE(w,
			`{"choices":[{"delta":{"content":"partial"}}]}`,
		)
	}))
	defer streamServerA.Close()
	streamServerB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		streamB.Add(1)
		p5SSE(w,
			`{"choices":[{"delta":{"content":"B"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
			`[DONE]`,
		)
	}))
	defer streamServerB.Close()
	p5AddProfile(t, e, "sa", streamServerA.URL+"/v1", "m", func(p *blackboard.AgentModelProfile) { p.MaxRetries = 1; p.Priority = 600 })
	p5AddProfile(t, e, "sb", streamServerB.URL+"/v1", "m", func(p *blackboard.AgentModelProfile) { p.Priority = 700 })
	streamProvider, _, err := e.ProviderPoolFor("", "r", "t", "sa")
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	var gotErr error
	for ev, err := range streamProvider.Stream(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("hi")}}) {
		if err != nil {
			gotErr = err
			break
		}
		if ev.Type == llm.SETextDelta {
			text.WriteString(ev.Text)
		}
	}
	// First attempt failed pre-yield, second attempt yielded "partial" then
	// dropped: the wrapper must surface an error and not call profile B.
	if gotErr == nil || text.String() != "partial" {
		t.Fatalf("stream text=%q err=%v", text.String(), gotErr)
	}
	if streamB.Load() != 0 {
		t.Fatalf("committed stream replayed to B (%d calls)", streamB.Load())
	}
	if streamA.Load() != 2 {
		t.Fatalf("pre-yield retry calls=%d, want 2", streamA.Load())
	}
}

func TestPhase5RateLimitContextWindowAndEffortProbe(t *testing.T) {
	p5SetModelKey(t)
	e, _ := phase3EngineWithSecrets(t, nil)
	var lastEffort atomic.Value
	var gotCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCalls.Add(1)
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		effort, _ := body["reasoning_effort"].(string)
		lastEffort.Store(effort)
		if effort != "" && effort != "high" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"unsupported reasoning_effort"}}`)
			return
		}
		p5OpenAIComplete(w, "ok")
	}))
	defer server.Close()
	p5AddProfile(t, e, "effort", server.URL+"/v1", "m", func(p *blackboard.AgentModelProfile) {
		p.ReasoningEffort = "high"
		p.ThinkingType = "enabled"
		p.RateLimitPerSec = 1
	})
	provider, _, err := e.ProviderPoolFor("", "r", "t", "effort")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, _, _, err := provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("one")}}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(lastEffort.Load().(string)) != "" {
		t.Fatalf("unverified effort was sent: %q", lastEffort.Load())
	}
	// Roller rate limit: the second call in the same second waits for the window.
	if _, _, _, err := provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("two")}}); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 900*time.Millisecond {
		t.Fatalf("shared rate limiter did not delay second call: %v", elapsed)
	}
	// Probe high (supported) and low (rejected); only verified high is sent.
	probe, err := e.probeEffort(t.Context(), "effort", "high", "enabled")
	if err != nil || !probe.Supported {
		t.Fatalf("high probe: %+v err=%v", probe, err)
	}
	low, err := e.probeEffort(t.Context(), "effort", "low", "enabled")
	if err != nil || low.Supported {
		t.Fatalf("low probe should be unsupported: %+v err=%v", low, err)
	}
	if _, _, _, err := provider.Complete(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("three")}}); err != nil {
		t.Fatal(err)
	}
	if lastEffort.Load().(string) != "high" {
		t.Fatalf("verified effort not sent: %q", lastEffort.Load())
	}

	// Context window filtering: a tiny-window profile is skipped for a big request.
	var smallCalls, bigCalls atomic.Int32
	smallServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { smallCalls.Add(1); p5OpenAIComplete(w, "small") }))
	defer smallServer.Close()
	bigServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { bigCalls.Add(1); p5OpenAIComplete(w, "big") }))
	defer bigServer.Close()
	eCtx, _ := phase3EngineWithSecrets(t, nil)
	p5AddProfile(t, eCtx, "tiny", smallServer.URL+"/v1", "m", func(p *blackboard.AgentModelProfile) { p.ContextWindow = 1024; p.Priority = 1100 })
	p5AddProfile(t, eCtx, "large", bigServer.URL+"/v1", "m", func(p *blackboard.AgentModelProfile) { p.ContextWindow = 131072; p.Priority = 1200 })
	ctxProvider, _, err := eCtx.ProviderPoolFor("", "r", "t", "tiny")
	if err != nil {
		t.Fatal(err)
	}
	bigReq := llm.CompletionRequest{
		System:   []string{strings.Repeat("context ", 5000)},
		Messages: []llm.Message{llm.UserText("hi")},
	}
	msg, _, _, err := ctxProvider.Complete(t.Context(), bigReq)
	if err != nil || msg.Text() != "big" || smallCalls.Load() != 0 || bigCalls.Load() != 1 {
		t.Fatalf("context filter msg=%q small=%d big=%d err=%v", msg.Text(), smallCalls.Load(), bigCalls.Load(), err)
	}
}

func TestPhase5ModelDiscoveryAndRawRecordRedaction(t *testing.T) {
	p5SetModelKey(t)
	e, _ := phase3EngineWithSecrets(t, func(c *Config) { c.RawModelRecords = true })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[{"id":"m-1"},{"id":"m-2"}]}`)
			return
		}
		p5OpenAIComplete(w, "secret response sk-1234567890abcdefXYZ")
	}))
	defer server.Close()
	p5AddProfile(t, e, "rec", server.URL+"/v1", "m", nil)
	models, err := e.discoverModels(t.Context(), "rec")
	if err != nil || len(models) != 2 || models[0] != "m-1" {
		t.Fatalf("discover models=%v err=%v", models, err)
	}
	provider, _, err := e.ProviderPoolFor("", "r", "t", "rec")
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, _ = provider.Complete(t.Context(), llm.CompletionRequest{
		System: []string{"api_key: sk-abcdefghijklmnop"}, Messages: []llm.Message{llm.UserText("hi")},
	})
	records, err := e.board.ListAgentModelRecords("", 10)
	if err != nil || len(records) == 0 {
		t.Fatalf("raw records: %+v err=%v", records, err)
	}
	blob, _ := json.Marshal(records)
	if strings.Contains(string(blob), "sk-1234567890abcdefXYZ") || strings.Contains(string(blob), "sk-abcdefghijklmnop") {
		t.Fatalf("raw record leaked credential: %s", blob)
	}
	if !strings.Contains(string(blob), "[REDACTED_CREDENTIAL]") {
		t.Fatalf("raw record redaction marker missing: %s", blob)
	}
}
