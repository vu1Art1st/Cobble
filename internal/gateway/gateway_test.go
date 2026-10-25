package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConfigFromEnvLongReasoningSettings(t *testing.T) {
	t.Setenv("COBBLE_MODEL_API_KEY", "key")
	t.Setenv("COBBLE_MODEL_BASE_URL", "https://example.test/v1")
	t.Setenv("COBBLE_MODEL", "model")
	t.Setenv("COBBLE_MODEL_TIMEOUT", "30m")
	t.Setenv("COBBLE_MODEL_RESPONSE_HEADER_TIMEOUT", "45s")
	t.Setenv("COBBLE_MODEL_STREAM_IDLE_TIMEOUT", "3m")
	t.Setenv("COBBLE_MODEL_MAX_RETRIES", "5")
	t.Setenv("COBBLE_MODEL_BACKOFF", "250ms")
	t.Setenv("COBBLE_MODEL_STREAM", "true")

	cfg, err := ConfigFromEnv().Validate()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Timeout != 30*time.Minute || cfg.ResponseHeaderTimeout != 45*time.Second ||
		cfg.StreamIdleTimeout != 3*time.Minute || cfg.MaxRetries != 5 ||
		cfg.Backoff != 250*time.Millisecond || !cfg.Stream {
		t.Fatalf("unexpected env config: %+v", cfg)
	}
}

func TestChatSuccessParsesContentAndUsage(t *testing.T) {
	var gotAuth, gotModel, gotFormat string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var req chatRequest
		json.NewDecoder(r.Body).Decode(&req)
		gotModel, gotFormat = req.Model, req.ResponseFormat.Type
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"{\"ok\":true}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
	}))
	defer srv.Close()

	c, err := New(Config{APIKey: "sk-test", BaseURL: srv.URL, Model: "deepseek-v4.1-flash"})
	if err != nil {
		t.Fatal(err)
	}
	content, usage, err := c.Chat(context.Background(), "sys", "user", 128)
	if err != nil {
		t.Fatal(err)
	}
	if content != `{"ok":true}` || usage.TotalTokens != 15 {
		t.Fatalf("content=%q usage=%+v", content, usage)
	}
	if gotAuth != "Bearer sk-test" || gotModel != "deepseek-v4.1-flash" || gotFormat != "json_object" {
		t.Fatalf("request missing fields: auth=%q model=%q format=%q", gotAuth, gotModel, gotFormat)
	}
}

func TestChatStreamParsesSSEAndUsage(t *testing.T) {
	var gotAccept string
	var gotStream bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAccept = r.Header.Get("Accept")
		var req chatRequest
		json.NewDecoder(r.Body).Decode(&req)
		gotStream = req.Stream
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"ok\\\":\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"true}\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15,\"completion_tokens_details\":{\"reasoning_tokens\":3}}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c, err := New(Config{APIKey: "sk-test", BaseURL: srv.URL, Model: "deepseek-v4.1-flash", Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	var chunks []string
	content, usage, err := c.ChatStream(context.Background(), "sys", "user", 128, func(ev StreamEvent) {
		if ev.ContentDelta != "" {
			chunks = append(chunks, ev.ContentDelta)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if content != `{"ok":true}` || strings.Join(chunks, "") != content {
		t.Fatalf("content=%q chunks=%v", content, chunks)
	}
	if usage.TotalTokens != 15 || usage.ReasoningTokens != 3 {
		t.Fatalf("usage=%+v", usage)
	}
	if !gotStream || gotAccept != "text/event-stream" {
		t.Fatalf("stream request missing fields: stream=%v accept=%q", gotStream, gotAccept)
	}
}

func TestChatStreamFinishReasonWithoutDoneMarker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"ok\\\":true}\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()

	c, err := New(Config{APIKey: "sk-test", BaseURL: srv.URL, Model: "test", Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	content, _, err := c.ChatStream(context.Background(), "s", "u", 128, nil)
	if err != nil {
		t.Fatal(err)
	}
	if content != `{"ok":true}` {
		t.Fatalf("content=%q", content)
	}
}

func TestUsageNormalizesCacheFormats(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want Usage
	}{
		{
			name: "openai cached tokens",
			raw:  `{"prompt_tokens":100,"completion_tokens":5,"total_tokens":105,"prompt_tokens_details":{"cached_tokens":80}}`,
			want: Usage{PromptTokens: 100, CompletionTokens: 5, TotalTokens: 105, CacheObserved: true, CacheReadTokens: 80, CacheHitTokens: 80, CacheMissTokens: 20},
		},
		{
			name: "deepseek hit miss tokens",
			raw:  `{"prompt_tokens":100,"completion_tokens":5,"total_tokens":105,"prompt_cache_hit_tokens":70,"prompt_cache_miss_tokens":30}`,
			want: Usage{PromptTokens: 100, CompletionTokens: 5, TotalTokens: 105, CacheObserved: true, CacheReadTokens: 70, CacheHitTokens: 70, CacheMissTokens: 30},
		},
		{
			name: "anthropic cache read write",
			raw:  `{"input_tokens":20,"output_tokens":5,"cache_read_input_tokens":80,"cache_creation_input_tokens":10}`,
			want: Usage{PromptTokens: 110, CompletionTokens: 5, TotalTokens: 115, CacheObserved: true, CacheReadTokens: 80, CacheWriteTokens: 10, CacheHitTokens: 80, CacheMissTokens: 20},
		},
		{
			name: "reported zero cache read",
			raw:  `{"prompt_tokens":100,"completion_tokens":5,"total_tokens":105,"prompt_tokens_details":{"cached_tokens":0}}`,
			want: Usage{PromptTokens: 100, CompletionTokens: 5, TotalTokens: 105, CacheObserved: true, CacheMissTokens: 100},
		},
		{
			name: "reasoning tokens",
			raw:  `{"prompt_tokens":100,"completion_tokens":50,"total_tokens":150,"completion_tokens_details":{"reasoning_tokens":30}}`,
			want: Usage{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150, ReasoningTokens: 30},
		},
		{
			name: "cache fields absent",
			raw:  `{"prompt_tokens":100,"completion_tokens":5,"total_tokens":105}`,
			want: Usage{PromptTokens: 100, CompletionTokens: 5, TotalTokens: 105},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got Usage
			if err := json.Unmarshal([]byte(tc.raw), &got); err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("usage = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestChatPreservesBaseURLPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{}"}}],"usage":{"total_tokens":1}}`)
	}))
	defer srv.Close()

	c, err := New(Config{APIKey: "k", BaseURL: srv.URL + "/tokenplan/v1/", Model: "deepseek-v4.1-flash"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Chat(context.Background(), "s", "u", 0); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/tokenplan/v1/chat/completions" {
		t.Fatalf("path=%q want /tokenplan/v1/chat/completions", gotPath)
	}
}

func TestChatRetries429WithBackoff(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			w.WriteHeader(429)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{}"}}],"usage":{"total_tokens":1}}`)
	}))
	defer srv.Close()

	c, err := New(Config{APIKey: "k", BaseURL: srv.URL, Backoff: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Chat(context.Background(), "s", "u", 0); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("calls=%d want 3", got)
	}
}

func TestChatRetries5xxThenFails(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(502)
	}))
	defer srv.Close()

	c, err := New(Config{APIKey: "k", BaseURL: srv.URL, Backoff: time.Millisecond, MaxRetries: 2})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.Chat(context.Background(), "s", "u", 0)
	if err == nil {
		t.Fatal("want error after exhausted retries")
	}
	if got := calls.Load(); got != 3 { // 1 initial + 2 retries
		t.Fatalf("calls=%d want 3", got)
	}
}

func TestChatAuthErrorNotRetried(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(401)
	}))
	defer srv.Close()

	c, err := New(Config{APIKey: "bad", BaseURL: srv.URL, Backoff: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Chat(context.Background(), "s", "u", 0); err == nil {
		t.Fatal("want 401 error")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls=%d want 1 (no retry on auth errors)", got)
	}
}

func TestBudgetExhaustion(t *testing.T) {
	b := NewBudget(100)
	b.SetChallengeHardLimit("pid1", 60)
	b.Commit("pid1", Usage{TotalTokens: 55})
	_, err := b.Reserve("pid1", 10)
	if !IsBudgetExhausted(err) {
		t.Fatalf("want challenge-scope exhaustion, got %v", err)
	}
	var e *ErrBudgetExhausted
	if !errors.As(err, &e) || e.Scope != "challenge" || e.ChallengeID != "pid1" {
		t.Fatalf("unexpected error detail: %+v", e)
	}
}

func TestBudgetChallengeSoftByDefault(t *testing.T) {
	b := NewBudget(1000)
	b.SetChallengeLimit("pid1", 60)
	b.Commit("pid1", Usage{TotalTokens: 55})
	if _, err := b.Reserve("pid1", 10); err != nil {
		t.Fatalf("soft challenge budget must not block model calls: %v", err)
	}
}

func TestBudgetTotalExhaustion(t *testing.T) {
	b := NewBudget(50)
	b.SetTotalHardLimit(50)
	b.Commit("pid1", Usage{TotalTokens: 40})
	b.Commit("pid2", Usage{TotalTokens: 10})
	_, err := b.Reserve("pid1", 1)
	if !IsBudgetExhausted(err) {
		t.Fatalf("want total exhaustion, got %v", err)
	}
	var e *ErrBudgetExhausted
	if !errors.As(err, &e) || e.Scope != "total" {
		t.Fatalf("scope mismatch: %+v", e)
	}
}

func TestBudgetTotalSoftByDefault(t *testing.T) {
	b := NewBudget(5)
	b.Commit("pid1", Usage{TotalTokens: 10})
	if _, err := b.Reserve("pid1", 1); err != nil {
		t.Fatalf("soft total budget must not block model calls: %v", err)
	}
}

func TestBudgetReservationsPreventConcurrentOverspend(t *testing.T) {
	b := NewBudget(100)
	b.SetTotalHardLimit(100)
	first, err := b.Reserve("pid1", 60)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Reserve("pid2", 60); !IsBudgetExhausted(err) {
		t.Fatalf("second concurrent reserve should exhaust hard total: %v", err)
	}
	b.Commit("pid1", Usage{TotalTokens: 50})
	b.ReleaseReservation(first)
	second, err := b.Reserve("pid2", 40)
	if err != nil {
		t.Fatal(err)
	}
	b.Commit("pid2", Usage{TotalTokens: 40})
	b.ReleaseReservation(second)
	if _, err := b.Reserve("pid3", 11); !IsBudgetExhausted(err) {
		t.Fatalf("committed total budget should be exhausted: %v", err)
	}
}

func TestParsePlanStrict(t *testing.T) {
	ok := `{"reasoning":"triage","challenges":[{"pid":"65711f4e2b1c3d4e5f607182","verdict":"continue","new_intents":[{"direction":"explore","kind":"run_tool","payload":{"tool":"file","params":{}},"rationale":"identify"}]}]}`
	if _, err := ParsePlan([]byte(ok)); err != nil {
		t.Fatalf("valid plan rejected: %v", err)
	}
	if _, err := ParsePlan([]byte(ok + "\n\t ")); err != nil {
		t.Fatalf("trailing whitespace rejected: %v", err)
	}

	bad := []string{
		`{"reasoning":"","challenges":[]}`,                                                                                      // empty
		`{"reasoning":"x","challenges":[{"pid":"p","verdict":"maybe"}]}`,                                                        // bad verdict
		`{"reasoning":"x","challenges":[{"pid":"p","verdict":"abandon"}]}`,                                                      // abandon w/o reason
		`{"reasoning":"x","challenges":[{"pid":"p","verdict":"continue","new_intents":[{"direction":"sideways","kind":"x"}]}]}`, // bad direction
		`{"reasoning":"x","challenges":[{"pid":"p","verdict":"continue"}],"unknown":1}`,                                         // unknown field
		ok + `{}`, // trailing JSON
	}
	for _, s := range bad {
		if _, err := ParsePlan([]byte(s)); err == nil {
			t.Errorf("invalid plan accepted: %s", s)
		}
	}
}

func TestParsePlanNormalizesStringifiedCollections(t *testing.T) {
	plan, err := ParsePlan([]byte(`{
		"reasoning":"normalize",
		"challenges":[{
			"pid":"p1",
			"verdict":"continue",
			"candidate_flags":"flag{one}",
			"new_intents":"[{\"id\":\"i1\",\"depends_on\":\"i0\",\"direction\":\"explore\",\"kind\":\"run_tool\",\"payload\":\"{\\\"tool\\\":\\\"file\\\",\\\"params\\\":{\\\"path\\\":\\\"x\\\"}}\",\"rationale\":\"inspect\"}]"
		}]
	}`))
	if err != nil {
		t.Fatalf("stringified collections rejected: %v", err)
	}
	cv := plan.Challenges[0]
	if len(cv.CandidateFlags) != 1 || cv.CandidateFlags[0] != "flag{one}" {
		t.Fatalf("candidate flags not normalized: %+v", cv.CandidateFlags)
	}
	if len(cv.NewIntents) != 1 || len(cv.NewIntents[0].DependsOn) != 1 || cv.NewIntents[0].DependsOn[0] != "i0" {
		t.Fatalf("intents not normalized: %+v", cv.NewIntents)
	}
}

func TestParsePlanDropsNonObjectCollectionItems(t *testing.T) {
	plan, err := ParsePlan([]byte(`{
		"reasoning":"normalize placeholder",
		"challenges":[{
			"pid":"p1",
			"verdict":"continue",
			"new_intents":[
				{"direction":"explore","kind":"run_tool","payload":{"tool":"file","params":{}}},
				"rationale_subsumed_by_payload_placeholder_do_not_use"
			]
		}]
	}`))
	if err != nil {
		t.Fatalf("non-object intent rejected: %v", err)
	}
	if got := len(plan.Challenges[0].NewIntents); got != 1 {
		t.Fatalf("new intents=%d want 1", got)
	}
}

func FuzzParsePlanNeverPanics(f *testing.F) {
	for _, seed := range []string{
		"",
		`{"reasoning":"x","challenges":[]}`,
		`{"reasoning":"x","challenges":[{"pid":"p","verdict":"continue"}]}`,
		`{"reasoning":"x","challenges":[{"pid":"p","verdict":"continue"}]}garbage`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParsePlan(data)
	})
}

func TestChatWritesModelAuditRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "model-calls", "audit.jsonl")
	c, err := New(Config{APIKey: "sk-secret", BaseURL: srv.URL, Model: "deepseek-v4.1-flash", AuditPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if _, usage, err := c.Chat(context.Background(), "system prompt", "user prompt", 128); err != nil {
		t.Fatal(err)
	} else if usage.TotalTokens != 15 {
		t.Fatalf("usage=%+v", usage)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("audit lines=%d want 1", len(lines))
	}
	var rec struct {
		System     string `json:"system"`
		User       string `json:"user"`
		Response   string `json:"response"`
		MaxTokens  int    `json:"max_tokens"`
		Attempts   int    `json:"attempts"`
		DurationMS int64  `json:"duration_ms"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.System != "system prompt" || rec.User != "user prompt" || rec.Response != `{"ok":true}` {
		t.Fatalf("bad audit record: %+v", rec)
	}
	if rec.MaxTokens != 128 || rec.Attempts != 1 || rec.DurationMS < 0 {
		t.Fatalf("bad audit metrics: %+v", rec)
	}
	if strings.Contains(string(data), "sk-secret") {
		t.Fatal("audit log leaked API key")
	}
}

func TestChatRejectsTruncatedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"partial\":"},"finish_reason":"length"}],"usage":{"completion_tokens":4096,"total_tokens":4096}}`)
	}))
	defer srv.Close()
	c, err := New(Config{APIKey: "k", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	content, usage, err := c.Chat(context.Background(), "s", "u", 4096)
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("want ErrTruncated, got %v", err)
	}
	if usage.CompletionTokens != 4096 {
		t.Fatalf("usage lost on truncation: %+v", usage)
	}
	if content != `{"partial":` {
		t.Fatalf("partial content lost on truncation: %q", content)
	}
}
