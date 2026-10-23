package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ErrTruncated means the provider stopped because max output tokens was reached.
var ErrTruncated = errors.New("gateway: response truncated at max tokens")

// Message is one chat-completions message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest is the wire shape we send. Only fields we control are present;
// no SDK, no extra headers.
type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []Message       `json:"messages"`
	Temperature    float64         `json:"temperature,omitempty"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

// Usage is the normalized token accounting returned by the API. Cache
// fields are normalized across OpenAI-, DeepSeek-, and Anthropic-compatible
// responses; CacheObserved distinguishes a reported zero from missing data.
type Usage struct {
	PromptTokens     int  `json:"prompt_tokens"`
	CompletionTokens int  `json:"completion_tokens"`
	TotalTokens      int  `json:"total_tokens"`
	CacheObserved    bool `json:"cache_observed"`
	CacheReadTokens  int  `json:"cache_read_tokens"`
	CacheWriteTokens int  `json:"cache_write_tokens"`
	CacheHitTokens   int  `json:"cache_hit_tokens"`
	CacheMissTokens  int  `json:"cache_miss_tokens"`
}

type usageWire struct {
	PromptTokens             int  `json:"prompt_tokens"`
	InputTokens              int  `json:"input_tokens"`
	CompletionTokens         int  `json:"completion_tokens"`
	OutputTokens             int  `json:"output_tokens"`
	TotalTokens              int  `json:"total_tokens"`
	CacheReadTokens          *int `json:"cache_read_tokens"`
	CacheWriteTokens         *int `json:"cache_write_tokens"`
	CacheHitTokens           *int `json:"cache_hit_tokens"`
	CacheMissTokens          *int `json:"cache_miss_tokens"`
	PromptCacheHitTokens     *int `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens    *int `json:"prompt_cache_miss_tokens"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
	CacheCreationTokens      *int `json:"cache_creation_tokens"`
	CachedTokens             *int `json:"cached_tokens"`
	PromptTokensDetails      *struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	InputTokensDetails *struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

// UnmarshalJSON normalizes provider-specific cache accounting fields into one
// stable Usage shape for JSONL audit records and SQLite metrics.
func (u *Usage) UnmarshalJSON(data []byte) error {
	var wire usageWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	promptTokens := wire.PromptTokens
	readTokens, hasRead := firstInt(wire.CacheReadTokens, wire.CacheReadInputTokens)
	writeTokens, hasWrite := firstInt(wire.CacheWriteTokens, wire.CacheCreationInputTokens, wire.CacheCreationTokens)
	hitTokens, hasHit := firstInt(wire.CacheHitTokens, wire.PromptCacheHitTokens)
	missTokens, hasMiss := firstInt(wire.CacheMissTokens, wire.PromptCacheMissTokens)
	cachedTokens := firstPtr(wire.CachedTokens)
	if wire.PromptTokensDetails != nil {
		cachedTokens = firstPtr(cachedTokens, wire.PromptTokensDetails.CachedTokens)
	}
	if wire.InputTokensDetails != nil {
		cachedTokens = firstPtr(cachedTokens, wire.InputTokensDetails.CachedTokens)
	}
	if cached, ok := firstInt(cachedTokens); ok && !hasRead {
		readTokens, hasRead = cached, true
	}
	cacheObserved := hasRead || hasWrite || hasHit || hasMiss || cachedTokens != nil
	if promptTokens == 0 {
		promptTokens = wire.InputTokens
		if hasRead {
			promptTokens += readTokens
		}
		if hasWrite {
			promptTokens += writeTokens
		}
	}
	if !hasRead && hasHit {
		readTokens, hasRead = hitTokens, true
	}
	if !hasHit && hasRead {
		hitTokens, hasHit = readTokens, true
	}
	if !hasMiss && cacheObserved {
		if wire.PromptTokens > 0 {
			missTokens = promptTokens - readTokens - writeTokens
		} else if wire.InputTokens > 0 {
			missTokens = wire.InputTokens
		}
		if missTokens < 0 {
			missTokens = 0
		}
		hasMiss = true
	}
	completionTokens := wire.CompletionTokens
	if completionTokens == 0 {
		completionTokens = wire.OutputTokens
	}
	totalTokens := wire.TotalTokens
	if totalTokens == 0 {
		totalTokens = promptTokens + completionTokens
	}
	*u = Usage{
		PromptTokens: promptTokens, CompletionTokens: completionTokens, TotalTokens: totalTokens,
		CacheObserved: cacheObserved, CacheReadTokens: readTokens, CacheWriteTokens: writeTokens,
		CacheHitTokens: hitTokens, CacheMissTokens: missTokens,
	}
	return nil
}

func firstInt(values ...*int) (int, bool) {
	for _, value := range values {
		if value != nil {
			return *value, true
		}
	}
	return 0, false
}

func firstPtr(values ...*int) *int {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

// chatResponse is the subset of the wire response we consume.
type chatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
}

// auditRecord is the durable transcript for one model call. The API key is
// intentionally absent; prompts and responses are retained for debugging.
type auditRecord struct {
	CallID     string    `json:"call_id"`
	Timestamp  time.Time `json:"timestamp"`
	Model      string    `json:"model"`
	System     string    `json:"system"`
	User       string    `json:"user"`
	MaxTokens  int       `json:"max_tokens"`
	Response   string    `json:"response"`
	Usage      Usage     `json:"usage"`
	DurationMS int64     `json:"duration_ms"`
	Attempts   int       `json:"attempts"`
	Error      string    `json:"error,omitempty"`
}

// Client talks to one OpenAI-compatible chat-completions endpoint.
type Client struct {
	cfg      Config
	hc       *http.Client
	auditMu  sync.Mutex
	auditSeq uint64
}

// New builds a gateway client.
func New(cfg Config) (*Client, error) {
	cfg, err := cfg.Validate()
	if err != nil {
		return nil, err
	}
	return &Client{cfg: cfg, hc: &http.Client{Timeout: cfg.Timeout}}, nil
}

// Chat performs one chat completion. system and user are the prompt halves;
// JSON mode is requested because every Cobble prompt demands a strict schema.
func (c *Client) Chat(ctx context.Context, system, user string, maxTokens int) (content string, usage Usage, err error) {
	started := time.Now()
	attempts := 0
	defer func() {
		if auditErr := c.writeAudit(auditRecord{
			System: system, User: user, MaxTokens: maxTokens,
			Response: content, Usage: usage, DurationMS: time.Since(started).Milliseconds(),
			Attempts: attempts, Error: errString(err),
		}); auditErr != nil && err == nil {
			err = fmt.Errorf("gateway: write model audit log: %w", auditErr)
		}
	}()

	req := chatRequest{
		Model:          c.cfg.Model,
		Messages:       []Message{{Role: "system", Content: system}, {Role: "user", Content: user}},
		ResponseFormat: &responseFormat{Type: "json_object"},
	}
	if maxTokens > 0 {
		req.MaxTokens = maxTokens
	}
	body, err := json.Marshal(req)
	if err != nil {
		return "", Usage{}, err
	}

	target := c.cfg.BaseURL + "/chat/completions"
	for attempt := 0; ; attempt++ {
		attempts = attempt + 1
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
		if err != nil {
			return "", Usage{}, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
		httpReq.Header.Set("Accept", "application/json")

		resp, err := c.hc.Do(httpReq)
		if err != nil {
			if attempt < c.cfg.MaxRetries && ctx.Err() == nil {
				if werr := sleepJitter(ctx, c.cfg.Backoff<<uint(attempt)); werr != nil {
					return "", Usage{}, werr
				}
				continue
			}
			return "", Usage{}, fmt.Errorf("gateway: network error: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxBodyBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return "", Usage{}, fmt.Errorf("gateway: read response: %w", readErr)
		}
		if int64(len(data)) > c.cfg.MaxBodyBytes {
			return "", Usage{}, fmt.Errorf("gateway: response exceeds %d bytes", c.cfg.MaxBodyBytes)
		}

		switch {
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			if attempt < c.cfg.MaxRetries {
				if werr := sleepJitter(ctx, c.cfg.Backoff<<uint(attempt)); werr != nil {
					return "", Usage{}, werr
				}
				continue
			}
			return "", Usage{}, fmt.Errorf("gateway: http %d after %d attempts: %s", resp.StatusCode, attempt+1, truncate(data, 300))
		case resp.StatusCode >= 400:
			// Auth/param errors: never retry, surface immediately.
			return "", Usage{}, fmt.Errorf("gateway: http %d: %s", resp.StatusCode, truncate(data, 300))
		}

		var cr chatResponse
		if err := json.Unmarshal(data, &cr); err != nil {
			return "", Usage{}, fmt.Errorf("gateway: decode response: %w", err)
		}
		if len(cr.Choices) == 0 {
			return "", Usage{}, fmt.Errorf("gateway: empty choices")
		}
		if strings.EqualFold(cr.Choices[0].FinishReason, "length") {
			return "", cr.Usage, fmt.Errorf("%w (max_tokens=%d)", ErrTruncated, maxTokens)
		}
		return cr.Choices[0].Message.Content, cr.Usage, nil
	}
}

// writeAudit appends one JSONL record. Audit failures are surfaced by Chat so
// an operator never silently loses the model transcript needed for debugging.
func (c *Client) writeAudit(r auditRecord) error {
	if c.cfg.AuditPath == "" {
		return nil
	}
	c.auditMu.Lock()
	defer c.auditMu.Unlock()
	c.auditSeq++
	r.CallID = fmt.Sprintf("%d-%d", time.Now().UnixNano(), c.auditSeq)
	r.Timestamp = time.Now().UTC()
	r.Model = c.cfg.Model

	if err := os.MkdirAll(filepath.Dir(c.cfg.AuditPath), 0o700); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	data, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	f, err := os.OpenFile(c.cfg.AuditPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// sleepJitter sleeps for d scaled by a random factor in [0.5, 1.5).
func sleepJitter(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	scaled := d/2 + time.Duration(rand.Int64N(int64(d)))
	t := time.NewTimer(scaled)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "...(truncated)"
}
