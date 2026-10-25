package gateway

import (
	"bufio"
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

// StreamEvent is one incremental model event. ContentDelta is assistant-visible
// text; ReasoningDelta is provider reasoning text when exposed.
type StreamEvent struct {
	ContentDelta   string `json:"content_delta,omitempty"`
	ReasoningDelta string `json:"reasoning_delta,omitempty"`
	FinishReason   string `json:"finish_reason,omitempty"`
	Usage          *Usage `json:"usage,omitempty"`
}

// StreamFunc receives incremental stream events. Implementations must be
// cheap: it runs on the model read goroutine.
type StreamFunc func(StreamEvent)

// chatRequest is the wire shape we send. Only fields we control are present;
// no SDK, no extra headers.
type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []Message       `json:"messages"`
	Temperature    float64         `json:"temperature,omitempty"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	Stream         bool            `json:"stream,omitempty"`
	StreamOptions  *streamOptions  `json:"stream_options,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// Usage is the normalized token accounting returned by the API. Cache
// fields are normalized across OpenAI-, DeepSeek-, and Anthropic-compatible
// responses; CacheObserved distinguishes a reported zero from missing data.
type Usage struct {
	PromptTokens     int  `json:"prompt_tokens"`
	CompletionTokens int  `json:"completion_tokens"`
	TotalTokens      int  `json:"total_tokens"`
	ReasoningTokens  int  `json:"reasoning_tokens,omitempty"`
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
	CompletionTokensDetails *struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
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
	reasoningTokens := 0
	if wire.CompletionTokensDetails != nil {
		if n, ok := firstInt(wire.CompletionTokensDetails.ReasoningTokens); ok {
			reasoningTokens = n
		}
	}
	totalTokens := wire.TotalTokens
	if totalTokens == 0 {
		totalTokens = promptTokens + completionTokens
	}
	*u = Usage{
		PromptTokens: promptTokens, CompletionTokens: completionTokens, TotalTokens: totalTokens,
		ReasoningTokens: reasoningTokens,
		CacheObserved:   cacheObserved, CacheReadTokens: readTokens, CacheWriteTokens: writeTokens,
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

type streamResponse struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *Usage `json:"usage"`
}

// auditRecord is the durable transcript for one model call. The API key is
// intentionally absent; prompts and responses are retained for debugging.
type auditRecord struct {
	CallID         string    `json:"call_id"`
	Timestamp      time.Time `json:"timestamp"`
	Model          string    `json:"model"`
	System         string    `json:"system"`
	User           string    `json:"user"`
	MaxTokens      int       `json:"max_tokens"`
	Streamed       bool      `json:"streamed,omitempty"`
	TTFBMS         int64     `json:"ttfb_ms,omitempty"`
	Response       string    `json:"response"`
	Usage          Usage     `json:"usage"`
	DurationMS     int64     `json:"duration_ms"`
	Attempts       int       `json:"attempts"`
	FinishReason   string    `json:"finish_reason,omitempty"`
	ReasoningChars int       `json:"reasoning_chars,omitempty"`
	Error          string    `json:"error,omitempty"`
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
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = cfg.ResponseHeaderTimeout
	transport.MaxIdleConnsPerHost = 16
	return &Client{cfg: cfg, hc: &http.Client{Timeout: cfg.Timeout, Transport: transport}}, nil
}

// Chat performs one chat completion and returns the full assistant content.
// When Config.Stream is set, it still uses SSE internally for lower TTFB.
func (c *Client) Chat(ctx context.Context, system, user string, maxTokens int) (string, Usage, error) {
	return c.ChatStream(ctx, system, user, maxTokens, nil)
}

// ChatStream performs one chat completion. If the client is configured for
// streaming, emit receives incremental events as they arrive.
func (c *Client) ChatStream(ctx context.Context, system, user string, maxTokens int, emit StreamFunc) (content string, usage Usage, err error) {
	started := time.Now()
	attempts := 0
	ttfbMS := int64(0)
	finishReason := ""
	reasoningChars := 0
	streamed := c.cfg.Stream
	var firstEventAt time.Time

	defer func() {
		if auditErr := c.writeAudit(auditRecord{
			System: system, User: user, MaxTokens: maxTokens,
			Streamed: streamed, TTFBMS: ttfbMS, Response: content, Usage: usage,
			DurationMS: time.Since(started).Milliseconds(), Attempts: attempts,
			FinishReason: finishReason, ReasoningChars: reasoningChars,
			Error: errString(err),
		}); auditErr != nil && err == nil {
			err = fmt.Errorf("gateway: write model audit log: %w", auditErr)
		}
	}()

	req := chatRequest{
		Model:          c.cfg.Model,
		Messages:       []Message{{Role: "system", Content: system}, {Role: "user", Content: user}},
		ResponseFormat: &responseFormat{Type: "json_object"},
		Stream:         c.cfg.Stream,
	}
	if c.cfg.Stream {
		req.StreamOptions = &streamOptions{IncludeUsage: true}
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
		if c.cfg.Stream {
			httpReq.Header.Set("Accept", "text/event-stream")
		} else {
			httpReq.Header.Set("Accept", "application/json")
		}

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

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxBodyBytes+1))
			resp.Body.Close()
			if attempt < c.cfg.MaxRetries {
				if werr := sleepJitter(ctx, c.cfg.Backoff<<uint(attempt)); werr != nil {
					return "", Usage{}, werr
				}
				continue
			}
			return "", Usage{}, fmt.Errorf("gateway: http %d after %d attempts: %s", resp.StatusCode, attempt+1, truncate(data, 300))
		}
		if resp.StatusCode >= 400 {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxBodyBytes+1))
			resp.Body.Close()
			return "", Usage{}, fmt.Errorf("gateway: http %d: %s", resp.StatusCode, truncate(data, 300))
		}

		if c.cfg.Stream {
			emitWrapped := func(ev StreamEvent) {
				if ev.ContentDelta != "" || ev.ReasoningDelta != "" {
					if firstEventAt.IsZero() {
						firstEventAt = time.Now()
						ttfbMS = firstEventAt.Sub(started).Milliseconds()
					}
					if ev.ReasoningDelta != "" {
						reasoningChars += len(ev.ReasoningDelta)
					}
				}
				if ev.FinishReason != "" {
					finishReason = ev.FinishReason
				}
				if ev.Usage != nil {
					usage = *ev.Usage
				}
				if emit != nil {
					emit(ev)
				}
			}
			content, usage, finishReason, err = c.readStream(resp.Body, emitWrapped)
			resp.Body.Close()
			if err != nil {
				return "", usage, err
			}
			if strings.EqualFold(finishReason, "length") {
				return content, usage, fmt.Errorf("%w (max_tokens=%d)", ErrTruncated, maxTokens)
			}
			return content, usage, nil
		}

		data, readErr := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxBodyBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return "", Usage{}, fmt.Errorf("gateway: read response: %w", readErr)
		}
		if int64(len(data)) > c.cfg.MaxBodyBytes {
			return "", Usage{}, fmt.Errorf("gateway: response exceeds %d bytes", c.cfg.MaxBodyBytes)
		}
		var cr chatResponse
		if err := json.Unmarshal(data, &cr); err != nil {
			return "", Usage{}, fmt.Errorf("gateway: decode response: %w", err)
		}
		if len(cr.Choices) == 0 {
			return "", Usage{}, fmt.Errorf("gateway: empty choices")
		}
		finishReason = cr.Choices[0].FinishReason
		if strings.EqualFold(finishReason, "length") {
			return cr.Choices[0].Message.Content, cr.Usage, fmt.Errorf("%w (max_tokens=%d)", ErrTruncated, maxTokens)
		}
		return cr.Choices[0].Message.Content, cr.Usage, nil
	}
}

func (c *Client) readStream(body io.Reader, emit StreamFunc) (content string, usage Usage, finishReason string, err error) {
	type streamLine struct {
		line string
		err  error
	}
	lines := make(chan streamLine)
	readerDone := make(chan struct{})
	defer close(readerDone)

	go func() {
		scanner := bufio.NewScanner(body)
		scanner.Buffer(make([]byte, 64*1024), int(c.cfg.MaxBodyBytes))
		defer func() {
			// Drain only what is needed to exit a send that raced with the
			// parser returning on finish_reason.
			select {
			case <-lines:
			default:
			}
		}()
		for scanner.Scan() {
			select {
			case lines <- streamLine{line: string(scanner.Bytes())}:
			case <-readerDone:
				return
			}
		}
		lines <- streamLine{err: scanner.Err()}
	}()
	var total int64
	idleTimeout := c.cfg.StreamIdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = DefaultStreamIdleTimeout
	}
	timer := time.NewTimer(idleTimeout)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return content, usage, finishReason, fmt.Errorf("gateway: stream idle timeout after %s", idleTimeout)
		case next, ok := <-lines:
			if !ok {
				return content, usage, finishReason, fmt.Errorf("gateway: stream reader stopped")
			}
			if next.err != nil {
				return content, usage, finishReason, fmt.Errorf("gateway: read stream: %w", next.err)
			}
			line := next.line
			total += int64(len(line)) + 1
			if total > c.cfg.MaxBodyBytes {
				return content, usage, finishReason, fmt.Errorf("gateway: stream response exceeds %d bytes", c.cfg.MaxBodyBytes)
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(idleTimeout)

			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, ":") || !strings.HasPrefix(trimmed, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
			if data == "" {
				continue
			}
			if data == "[DONE]" {
				return content, usage, finishReason, nil
			}
			var sr streamResponse
			if err := json.Unmarshal([]byte(data), &sr); err != nil {
				return content, usage, finishReason, fmt.Errorf("gateway: decode stream event: %w", err)
			}
			for _, choice := range sr.Choices {
				if choice.FinishReason != "" {
					finishReason = choice.FinishReason
				}
				delta := choice.Delta.Content
				reasoning := choice.Delta.ReasoningContent
				if reasoning == "" {
					reasoning = choice.Delta.Reasoning
				}
				if delta != "" {
					content += delta
				}
				if delta != "" || reasoning != "" {
					if emit != nil {
						emit(StreamEvent{ContentDelta: delta, ReasoningDelta: reasoning, FinishReason: choice.FinishReason})
					}
				}
			}
			if finishReason != "" {
				if sr.Usage != nil {
					usage = *sr.Usage
					if emit != nil {
						u := usage
						emit(StreamEvent{Usage: &u})
					}
				}
				return content, usage, finishReason, nil
			}
		}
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
