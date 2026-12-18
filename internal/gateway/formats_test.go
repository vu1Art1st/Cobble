package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewayRejectsUnsupportedFormat(t *testing.T) {
	if _, err := New(Config{APIKey: "k", BaseURL: "https://example.test/v1", Format: "grpc"}); err == nil ||
		!strings.Contains(err.Error(), "unsupported model format") {
		t.Fatalf("expected unsupported format error, got %v", err)
	}
	t.Setenv("COBBLE_MODEL_API_KEY", "k")
	t.Setenv("COBBLE_MODEL_BASE_URL", "https://example.test/v1")
	t.Setenv("COBBLE_MODEL_FORMAT", "anthropic")
	if got := ConfigFromEnv().Format; got != "anthropic" {
		t.Fatalf("COBBLE_MODEL_FORMAT not read: %q", got)
	}
}

func TestGatewayAnthropicFormatRequestAndResponse(t *testing.T) {
	var seenPath, seenKey, seenVersion string
	var seenBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenKey = r.Header.Get("x-api-key")
		seenVersion = r.Header.Get("anthropic-version")
		_ = json.NewDecoder(r.Body).Decode(&seenBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"content":[{"type":"text","text":"{\"ok\":true}"}],
			"stop_reason":"end_turn",
			"usage":{"input_tokens":7,"output_tokens":3,"cache_read_input_tokens":2}
		}`))
	}))
	defer server.Close()
	client, err := New(Config{APIKey: "secret", BaseURL: server.URL + "/v1", Model: "claude-x", Format: "anthropic", Stream: false})
	if err != nil {
		t.Fatal(err)
	}
	content, usage, err := client.Chat(context.Background(), "system prompt", "hello", 128)
	if err != nil {
		t.Fatal(err)
	}
	if seenPath != "/v1/messages" || seenKey != "secret" || seenVersion != "2023-06-01" {
		t.Fatalf("anthropic mapping wrong: path=%q key=%q version=%q", seenPath, seenKey, seenVersion)
	}
	if seenBody["model"] != "claude-x" || seenBody["system"] != "system prompt" || seenBody["max_tokens"] != float64(128) {
		t.Fatalf("anthropic body wrong: %+v", seenBody)
	}
	if content != `{"ok":true}` || usage.PromptTokens != 9 || usage.CompletionTokens != 3 || usage.TotalTokens != 12 {
		t.Fatalf("anthropic response decode wrong: content=%q usage=%+v", content, usage)
	}
}

func TestGatewayOpenAIResponsesFormatRequestAndResponse(t *testing.T) {
	var seenPath, seenAuth string
	var seenBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&seenBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status":"completed",
			"output":[{"type":"message","content":[{"type":"output_text","text":"{\"answer\":42}"}]}],
			"usage":{"input_tokens":5,"output_tokens":4,"total_tokens":9}
		}`))
	}))
	defer server.Close()
	client, err := New(Config{APIKey: "secret", BaseURL: server.URL + "/v1", Model: "gpt-x", Format: "openai-responses", Stream: false})
	if err != nil {
		t.Fatal(err)
	}
	content, usage, err := client.Chat(context.Background(), "sys", "question", 64)
	if err != nil {
		t.Fatal(err)
	}
	if seenPath != "/v1/responses" || seenAuth != "Bearer secret" {
		t.Fatalf("responses mapping wrong: path=%q auth=%q", seenPath, seenAuth)
	}
	if seenBody["model"] != "gpt-x" || seenBody["max_output_tokens"] != float64(64) {
		t.Fatalf("responses body wrong: %+v", seenBody)
	}
	input, ok := seenBody["input"].([]any)
	if !ok || len(input) != 2 {
		t.Fatalf("responses input wrong: %+v", seenBody["input"])
	}
	if content != `{"answer":42}` || usage.PromptTokens != 5 || usage.CompletionTokens != 4 {
		t.Fatalf("responses decode wrong: content=%q usage=%+v", content, usage)
	}
}

func TestGatewayAnthropicAndResponsesStreaming(t *testing.T) {
	anthropic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":4}}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hel\"}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"lo\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"},\"usage\":{\"output_tokens\":2}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer anthropic.Close()
	client, err := New(Config{APIKey: "k", BaseURL: anthropic.URL, Model: "m", Format: "anthropic", Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	content, usage, err := client.Chat(context.Background(), "s", "u", 10)
	if err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("expected truncated error, got content=%q usage=%+v err=%v", content, usage, err)
	}
	if content != "hello" || usage.PromptTokens != 4 || usage.CompletionTokens != 2 {
		t.Fatalf("anthropic stream decode wrong: content=%q usage=%+v", content, usage)
	}

	responses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"{\\\"ok\\\":\"}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"true}\"}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":3,\"output_tokens\":2,\"total_tokens\":5}}}\n\n"))
	}))
	defer responses.Close()
	client, err = New(Config{APIKey: "k", BaseURL: responses.URL, Model: "m", Format: "openai-responses", Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	content, usage, err = client.Chat(context.Background(), "s", "u", 10)
	if err != nil {
		t.Fatal(err)
	}
	if content != `{"ok":true}` || usage.PromptTokens != 3 || usage.CompletionTokens != 2 {
		t.Fatalf("responses stream decode wrong: content=%q usage=%+v", content, usage)
	}
}
