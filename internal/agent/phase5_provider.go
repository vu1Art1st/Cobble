package agent

// Phase 5 provider resilience: ordered failover pool, failure classification,
// persistent circuit breaker/cooldown, safe-window retries, shared rolling rate
// limiting, usage accounting and optional raw wire recording. The pool design
// and failure taxonomy are adapted from prtseek v2.1.0 llmpool/,
// agent/request_limiter.go and agent/provider.go (AGPL-3.0);
// see docs/licensing/provenance.md.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/norma/llm"

	"cobble/internal/blackboard"
)

var (
	ErrNoAvailableModel  = errors.New("agent: no configured model profile is available")
	errEmptyModelReply   = errors.New("agent: model returned an empty response")
	errStreamInterrupted = errors.New("agent: model stream ended before a terminal event")
)

// ---- failure classification ----

type modelFailure struct {
	Class       string
	Status      int
	Hard        bool
	Retry       bool
	Failover    bool
	RetryAfter  time.Duration
	SafeMessage string
}

var modelStatusRe = regexp.MustCompile(`(?i)status (\d{3})`)

func isQuotaMessage(s string) bool {
	s = strings.ToLower(s)
	for _, needle := range []string{"insufficient_quota", "quota exhausted", "quota exceeded", "out of credit", "no credit", "insufficient balance", "balance insufficient", "quota", "额度", "余额不足", "欠费"} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

func isContextLengthMessage(s string) bool {
	s = strings.ToLower(s)
	for _, needle := range []string{"context_length", "maximum context", "context length", "too many tokens", "max_tokens_exceeded", "prompt is too long", "输入过长"} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

func classifyModelError(parent context.Context, err error) modelFailure {
	msg := ""
	status := 0
	if err != nil {
		msg = RedactResearchText(strings.TrimSpace(err.Error()))
		if m := modelStatusRe.FindStringSubmatch(err.Error()); m != nil {
			status, _ = strconv.Atoi(m[1])
		}
	}
	safe := truncateText(strings.ReplaceAll(msg, "\n", " "), 300)
	if err == nil {
		return modelFailure{Class: "unknown", Failover: true, SafeMessage: safe}
	}
	if parent != nil && parent.Err() != nil {
		cls := "cancelled"
		if errors.Is(parent.Err(), context.DeadlineExceeded) {
			cls = "timeout"
		}
		return modelFailure{Class: cls, Retry: false, Failover: false, SafeMessage: safe}
	}
	var fp *FlashProtocolError
	if errors.As(err, &fp) {
		return modelFailure{Class: "protocol", Status: status, Retry: false, Failover: false, SafeMessage: safe}
	}
	if errors.Is(err, context.Canceled) {
		return modelFailure{Class: "cancelled", Retry: false, Failover: false, SafeMessage: safe}
	}
	if errors.Is(err, errEmptyModelReply) || strings.Contains(strings.ToLower(msg), "empty response") {
		return modelFailure{Class: "empty", Status: status, Retry: true, Failover: true, SafeMessage: safe}
	}
	if errors.Is(err, errStreamInterrupted) || strings.Contains(strings.ToLower(msg), "unexpected eof") {
		return modelFailure{Class: "stream_interrupted", Status: status, Retry: false, Failover: false, SafeMessage: safe}
	}
	if status == 402 || (status == 429 && isQuotaMessage(msg)) || (status == 0 && isQuotaMessage(msg)) {
		return modelFailure{Class: "quota", Status: 402, Hard: true, Retry: false, Failover: true, SafeMessage: safe}
	}
	if status == 401 {
		return modelFailure{Class: "auth", Status: 401, Hard: true, Retry: false, Failover: true, SafeMessage: safe}
	}
	if status == 403 {
		return modelFailure{Class: "forbidden", Status: 403, Hard: true, Retry: false, Failover: true, SafeMessage: safe}
	}
	if status == 404 {
		return modelFailure{Class: "not_found", Status: 404, Hard: true, Retry: false, Failover: true, SafeMessage: safe}
	}
	if status == 400 || status == 413 || status == 422 || isContextLengthMessage(msg) {
		cls := "invalid_request"
		if isContextLengthMessage(msg) {
			cls = "context_length"
		}
		return modelFailure{Class: cls, Status: status, Retry: false, Failover: false, SafeMessage: safe}
	}
	if status == 429 {
		return modelFailure{Class: "rate_limit", Status: 429, Retry: true, Failover: true, SafeMessage: safe}
	}
	if status == 408 || status >= 500 {
		return modelFailure{Class: "server", Status: status, Retry: true, Failover: true, SafeMessage: safe}
	}
	if status == 0 {
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "context") && (strings.Contains(lower, "length") || strings.Contains(lower, "token")) {
			return modelFailure{Class: "context_length", Retry: false, Failover: false, SafeMessage: safe}
		}
		if strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded") {
			return modelFailure{Class: "timeout", Retry: true, Failover: true, SafeMessage: safe}
		}
		if strings.Contains(lower, "connection") || strings.Contains(lower, "eof") || strings.Contains(lower, "no such host") || strings.Contains(lower, "reset by peer") || strings.Contains(lower, "network") {
			return modelFailure{Class: "network", Retry: true, Failover: true, SafeMessage: safe}
		}
	}
	return modelFailure{Class: "unknown", Status: status, Retry: true, Failover: true, SafeMessage: safe}
}

// ---- shared rolling rate limiter ----

type modelRateLimiter struct {
	mu      sync.Mutex
	windows [2]struct {
		period time.Duration
		limit  int
	}
	sent    []time.Time
	changed chan struct{}
}

func newModelRateLimiter(perSec, perMin int) *modelRateLimiter {
	l := &modelRateLimiter{changed: make(chan struct{})}
	l.configure(perSec, perMin)
	return l
}

func (l *modelRateLimiter) configure(perSec, perMin int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.windows[0] = struct {
		period time.Duration
		limit  int
	}{time.Second, perSec}
	l.windows[1] = struct {
		period time.Duration
		limit  int
	}{time.Minute, perMin}
	if l.changed != nil {
		close(l.changed)
	}
	l.changed = make(chan struct{})
}

func (l *modelRateLimiter) wait(ctx context.Context) error {
	if l == nil {
		return ctx.Err()
	}
	for {
		l.mu.Lock()
		if err := ctx.Err(); err != nil {
			l.mu.Unlock()
			return err
		}
		now := time.Now()
		// Keep at least a minute of history so changing limits cannot overbook.
		first := 0
		for first+1 < len(l.sent) && !l.sent[first].After(now.Add(-time.Minute)) {
			first++
		}
		l.sent = l.sent[first:]
		var delay time.Duration
		for _, w := range l.windows {
			if w.limit <= 0 {
				continue
			}
			start := len(l.sent)
			for start > 0 && l.sent[start-1].After(now.Add(-w.period)) {
				start--
			}
			count := len(l.sent) - start
			if count >= w.limit {
				d := l.sent[len(l.sent)-w.limit].Add(w.period).Sub(now)
				if d > delay {
					delay = d
				}
			}
		}
		if delay <= 0 {
			l.sent = append(l.sent, now)
			l.mu.Unlock()
			return nil
		}
		changed := l.changed
		l.mu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-changed:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (e *Engine) rateLimiterFor(spec modelProfileSpec) *modelRateLimiter {
	e.modelMu.Lock()
	defer e.modelMu.Unlock()
	if e.limiters == nil {
		e.limiters = map[string]*modelRateLimiter{}
	}
	key := spec.ID
	l := e.limiters[key]
	if l == nil {
		l = newModelRateLimiter(spec.Info.RateLimitPerSec, spec.Info.RateLimitPerMin)
		e.limiters[key] = l
	} else {
		l.configure(spec.Info.RateLimitPerSec, spec.Info.RateLimitPerMin)
	}
	return l
}

// ---- health persistence ----

func (e *Engine) recordModelSuccess(spec modelProfileSpec, latency time.Duration) {
	now := e.now().Unix()
	e.modelMu.Lock()
	health, _, err := e.board.GetAgentModelHealth(spec.ID)
	if err != nil {
		e.modelMu.Unlock()
		return
	}
	health.ProfileID = spec.ID
	health.State = "healthy"
	health.ConsecutiveFailures = 0
	health.HardFailure = false
	health.CooldownUntil = 0
	health.LastErrorClass = ""
	health.LastError = ""
	health.LastAttemptAt = now
	health.LastSuccessAt = now
	health.LatencyMS = latency.Milliseconds()
	health.UpdatedAt = now
	_ = e.board.UpsertAgentModelHealth(health)
	e.modelMu.Unlock()
}

func (e *Engine) modelSoftTrip() int { return 3 }

func (e *Engine) modelHardCooldown() time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("COBBLE_MODEL_HARD_COOLDOWN"))); err == nil && d > 0 {
		return d
	}
	return 30 * time.Minute
}

func (e *Engine) modelCooldownFor(failures int, hard bool) time.Duration {
	if hard {
		return e.modelHardCooldown()
	}
	switch {
	case failures >= 9:
		return 30 * time.Minute
	case failures >= 6:
		return 5 * time.Minute
	case failures >= 3:
		return time.Minute
	default:
		return 0
	}
}

// recordModelFailure increments the consecutive failure counter and opens the
// breaker when the failure is hard or the soft threshold is reached. It returns
// true when this call tripped the breaker (cooldown set).
func (e *Engine) recordModelFailure(spec modelProfileSpec, fail modelFailure, latency time.Duration) bool {
	now := e.now()
	nowUnix := now.Unix()
	e.modelMu.Lock()
	health, ok, err := e.board.GetAgentModelHealth(spec.ID)
	if err != nil {
		e.modelMu.Unlock()
		return false
	}
	if !ok {
		health = blackboard.AgentModelHealth{ProfileID: spec.ID}
	}
	health.ProfileID = spec.ID
	health.ConsecutiveFailures++
	health.LastErrorClass = fail.Class
	health.LastError = fail.SafeMessage
	health.LastAttemptAt = nowUnix
	health.LatencyMS = latency.Milliseconds()
	health.UpdatedAt = nowUnix
	tripped := false
	if fail.Hard {
		health.HardFailure = true
		health.CooldownUntil = now.Add(e.modelCooldownFor(health.ConsecutiveFailures, true)).Unix()
		tripped = true
	} else if health.ConsecutiveFailures >= e.modelSoftTrip() {
		health.CooldownUntil = now.Add(e.modelCooldownFor(health.ConsecutiveFailures, false)).Unix()
		tripped = true
	}
	switch {
	case health.HardFailure:
		health.State = "hard"
	case health.CooldownUntil > nowUnix:
		health.State = "cooling"
	case health.ConsecutiveFailures > 0:
		health.State = "degraded"
	default:
		health.State = "healthy"
	}
	_ = e.board.UpsertAgentModelHealth(health)
	e.modelMu.Unlock()
	e.emitEvent("", "", "", "model.health", map[string]any{
		"profile_id": spec.ID, "state": health.State, "failures": health.ConsecutiveFailures,
		"error_class": fail.Class, "cooldown_until": health.CooldownUntil, "tripped": tripped,
	})
	return tripped
}

func (e *Engine) recordModelDeterministicError(spec modelProfileSpec, fail modelFailure, latency time.Duration) {
	now := e.now().Unix()
	e.modelMu.Lock()
	defer e.modelMu.Unlock()
	health, ok, err := e.board.GetAgentModelHealth(spec.ID)
	if err != nil {
		return
	}
	if !ok {
		health = blackboard.AgentModelHealth{ProfileID: spec.ID, State: "healthy"}
	}
	health.LastErrorClass = fail.Class
	health.LastError = fail.SafeMessage
	health.LastAttemptAt = now
	health.LatencyMS = latency.Milliseconds()
	health.UpdatedAt = now
	_ = e.board.UpsertAgentModelHealth(health)
}

func (e *Engine) modelHealthOpen(spec modelProfileSpec, now time.Time) (bool, blackboard.AgentModelHealth) {
	e.modelMu.Lock()
	defer e.modelMu.Unlock()
	h, ok, err := e.board.GetAgentModelHealth(spec.ID)
	if err != nil || !ok {
		return false, blackboard.AgentModelHealth{}
	}
	return h.CooldownUntil > now.Unix(), h
}

// ---- provider construction ----

func (e *Engine) modelHTTPClient(spec modelProfileSpec, sessionID, runID string, record bool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	proxy := strings.TrimSpace(spec.Info.Proxy)
	if proxy == "" {
		proxy = strings.TrimSpace(e.cfg.Proxy)
	}
	if proxy != "" {
		if u, err := url.Parse(proxy); err == nil && u.Scheme != "" {
			tr.Proxy = http.ProxyURL(u)
		}
	} else {
		tr.Proxy = http.ProxyFromEnvironment
	}
	var rt http.RoundTripper = tr
	if record && e.cfg.RawModelRecords {
		rt = &modelRecordingTransport{base: rt, engine: e, profileID: spec.ID, model: spec.Info.Model, sessionID: sessionID, runID: runID}
	}
	if strings.TrimSpace(spec.Info.SessionHeaderKey) != "" {
		rt = &modelHeaderTransport{base: rt, key: strings.TrimSpace(spec.Info.SessionHeaderKey), value: sessionID}
	}
	if format, _ := normFormat(spec.Info.Format); format == llm.FormatOpenAI && isDeepSeekFlashModel(spec.Info.Model) {
		// Serialize complete indexed tool calls before norma sees interleaved deltas.
		rt = flashStreamTransport{base: rt}
	}
	return &http.Client{Transport: rt}
}

func (e *Engine) verifiedEffort(spec modelProfileSpec) string {
	effort := strings.TrimSpace(spec.Info.ReasoningEffort)
	if effort == "" {
		return ""
	}
	if spec.Fake {
		return ""
	}
	if spec.KeyHash == "" {
		return ""
	}
	p, ok, err := e.board.GetAgentEffortProbe(spec.ID, spec.Info.Format, spec.Info.Model, spec.KeyHash, effort, spec.Info.ThinkingType)
	if err != nil || !ok || !p.Supported {
		return ""
	}
	return effort
}

func (e *Engine) providerForSpec(spec modelProfileSpec) (llm.Provider, error) {
	return e.providerForSpecOptions(spec, e.verifiedEffort(spec), spec.Info.ThinkingType)
}

func (e *Engine) providerForSpecOptions(spec modelProfileSpec, effort, thinking string) (llm.Provider, error) {
	if spec.Fake || spec.Info.Format == "fake" {
		if !e.cfg.EnableFake {
			return nil, fmt.Errorf("%w: fake provider is disabled", ErrModelNotConfigured)
		}
		return newFakeProvider(), nil
	}
	format, err := normFormat(spec.Info.Format)
	if err != nil {
		return nil, err
	}
	if spec.APIKey == "" {
		return nil, fmt.Errorf("%w: profile %q has no API key", ErrModelNotConfigured, spec.ID)
	}
	baseURL := strings.TrimSpace(spec.Info.BaseURL)
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	client := e.modelHTTPClient(spec, "", "", false)
	cfg := llm.Config{
		Format: format, BaseURL: baseURL, APIKey: spec.APIKey, Model: spec.Info.Model,
		HTTPClient: client, MaxRetries: -1, EmptyResponseRetries: -1,
		ThinkingType: strings.TrimSpace(thinking), ReasoningEffort: strings.TrimSpace(effort),
	}
	base, err := llm.NewProvider(cfg)
	if err != nil {
		return nil, err
	}
	if isDeepSeekFlashModel(spec.Info.Model) {
		if format == llm.FormatOpenAI {
			return newFlashProvider(base, flashConfig{ThinkingType: strings.TrimSpace(thinking), ReasoningEffort: strings.TrimSpace(effort)}), nil
		}
		if format == llm.FormatOpenAIResponses {
			return newFlashResponsesProvider(cfg, client)
		}
	}
	return base, nil
}

// providerForSpecRuntime builds a provider with session-aware recording/header.
func (e *Engine) providerForSpecRuntime(spec modelProfileSpec, sessionID, runID string) (llm.Provider, error) {
	if spec.Fake || spec.Info.Format == "fake" {
		if !e.cfg.EnableFake {
			return nil, fmt.Errorf("%w: fake provider is disabled", ErrModelNotConfigured)
		}
		return newFakeProvider(), nil
	}
	format, err := normFormat(spec.Info.Format)
	if err != nil {
		return nil, err
	}
	if spec.APIKey == "" {
		return nil, fmt.Errorf("%w: profile %q has no API key", ErrModelNotConfigured, spec.ID)
	}
	baseURL := strings.TrimSpace(spec.Info.BaseURL)
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	client := e.modelHTTPClient(spec, sessionID, runID, true)
	cfg := llm.Config{
		Format: format, BaseURL: baseURL, APIKey: spec.APIKey, Model: spec.Info.Model,
		HTTPClient: client, MaxRetries: -1, EmptyResponseRetries: -1,
		ThinkingType: spec.Info.ThinkingType, ReasoningEffort: e.verifiedEffort(spec),
	}
	base, err := llm.NewProvider(cfg)
	if err != nil {
		return nil, err
	}
	if isDeepSeekFlashModel(spec.Info.Model) {
		if format == llm.FormatOpenAI {
			return newFlashProvider(base, flashConfig{ThinkingType: spec.Info.ThinkingType, ReasoningEffort: cfg.ReasoningEffort}), nil
		}
		if format == llm.FormatOpenAIResponses {
			return newFlashResponsesProvider(cfg, client)
		}
	}
	return base, nil
}

// ---- wire transport helpers ----

type modelHeaderTransport struct {
	base  http.RoundTripper
	key   string
	value string
}

func (t *modelHeaderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.key != "" && t.value != "" && req.Header.Get(t.key) == "" {
		req = req.Clone(req.Context())
		req.Header.Set(t.key, t.value)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

const modelRecordLimit = 256 << 10

type modelRecordingTransport struct {
	base      http.RoundTripper
	engine    *Engine
	profileID string
	model     string
	sessionID string
	runID     string
}

func (t *modelRecordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var reqBody []byte
	truncated := false
	if req.Body != nil {
		data, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		req = req.Clone(req.Context())
		req.Body = io.NopCloser(bytes.NewReader(data))
		req.ContentLength = int64(len(data))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
		if len(data) > modelRecordLimit {
			reqBody, truncated = data[:modelRecordLimit], true
		} else {
			reqBody = data
		}
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	resp, err := base.RoundTrip(req)
	if err != nil || resp == nil {
		return resp, err
	}
	rec := &modelWireBody{ReadCloser: resp.Body, transport: t, request: reqBody, requestTruncated: truncated}
	resp.Body = rec
	return resp, nil
}

type modelWireBody struct {
	io.ReadCloser
	transport        *modelRecordingTransport
	request          []byte
	requestTruncated bool
	respBuf          bytes.Buffer
	respTruncated    bool
	once             sync.Once
}

func (b *modelWireBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 && b.respBuf.Len() < modelRecordLimit {
		remaining := modelRecordLimit - b.respBuf.Len()
		if n > remaining {
			b.respBuf.Write(p[:remaining])
			b.respTruncated = true
		} else {
			b.respBuf.Write(p[:n])
		}
	} else if n > 0 {
		b.respTruncated = true
	}
	if err != nil {
		b.flush()
	}
	return n, err
}

func (b *modelWireBody) Close() error {
	err := b.ReadCloser.Close()
	b.flush()
	return err
}

func (b *modelWireBody) flush() {
	b.once.Do(func() {
		t := b.transport
		reqText := researchRedactJSON(b.request)
		respText := researchRedactJSON(b.respBuf.Bytes())
		_ = t.engine.board.InsertAgentModelRecord(blackboard.AgentModelRecord{
			SessionID: t.sessionID, RunID: t.runID, ProfileID: t.profileID, Model: t.model,
			Kind: "wire", Request: reqText, Response: respText,
			Truncated: b.requestTruncated || b.respTruncated, Redacted: true,
		})
		_ = t.engine.board.PruneAgentModelRecords(500)
	})
}

func requestChars(req llm.CompletionRequest) int {
	if b, err := json.Marshal(req); err == nil {
		return len(b)
	}
	return 0
}

func usageOf(usage llm.Usage) (int, int, int, int) {
	return usage.InputTokens, usage.OutputTokens, usage.CacheReadTokens, usage.CacheWriteTokens
}

func (e *Engine) recordModelUsage(sessionID, runID string, spec modelProfileSpec, attempt int, status, class, transferredFrom string, started time.Time, usage llm.Usage, reqChars, respChars int) {
	ended := e.now()
	input, output, cacheRead, cacheWrite := usageOf(usage)
	_ = e.board.InsertAgentModelUsage(blackboard.AgentModelUsage{
		SessionID: sessionID, RunID: runID, ProfileID: spec.ID, Model: spec.Info.Model,
		Attempt: attempt, Status: status, ErrorClass: class, TransferredFrom: transferredFrom,
		StartedAt: started.Unix(), EndedAt: ended.Unix(), LatencyMS: ended.Sub(started).Milliseconds(),
		InputTokens: input, OutputTokens: output, CacheReadTokens: cacheRead,
		CacheWriteTokens: cacheWrite, RequestChars: reqChars, ResponseChars: respChars,
	})
}

// ---- ordered pool ----

type resilientProvider struct {
	engine    *Engine
	sessionID string
	runID     string
	turnID    string
	specs     []modelProfileSpec
}

// ProviderPoolFor resolves the effective profile and builds an ordered failover
// pool. The first candidate is the effective profile (session > role > global
// default > environment default); remaining enabled pool profiles follow ordered
// by default flag, priority and id.
func (e *Engine) ProviderPoolFor(sessionID, runID, turnID, effectiveID string) (llm.Provider, ModelProfileInfo, error) {
	effectiveID = strings.TrimSpace(effectiveID)
	if effectiveID == "" {
		effectiveID = e.effectiveGlobalProfileID()
	}
	var specs []modelProfileSpec
	seen := map[string]bool{}
	var prefErr error
	pref, err := e.resolveProfileSpec(effectiveID)
	if err != nil {
		prefErr = err
	} else {
		specs = append(specs, pref)
		seen[pref.ID] = true
	}
	rows, err := e.board.ListAgentModelProfiles()
	if err != nil {
		return nil, ModelProfileInfo{}, err
	}
	for _, row := range rows {
		if seen[row.ID] || !row.Enabled || !row.PoolEnabled {
			continue
		}
		spec, serr := e.resolveProfileSpec(row.ID)
		if serr != nil {
			continue
		}
		specs = append(specs, spec)
		seen[spec.ID] = true
	}
	// Environment fallback is only a pool member when no DB profile exists at
	// all (the explicit session/role profile still wins when present).
	if len(specs) == 0 {
		if spec, serr := e.resolveProfileSpec("default"); serr == nil {
			specs = append(specs, spec)
			seen["default"] = true
		}
	}
	if len(specs) == 0 {
		if prefErr != nil {
			return nil, ModelProfileInfo{}, prefErr
		}
		return nil, ModelProfileInfo{}, fmt.Errorf("%w", ErrNoAvailableModel)
	}
	return &resilientProvider{engine: e, sessionID: sessionID, runID: runID, turnID: turnID, specs: specs}, specs[0].Info, nil
}

func estimateRequestTokens(req llm.CompletionRequest) int {
	n := 0
	for _, s := range req.System {
		n += len(s)
	}
	var blockLen func([]llm.ContentBlock) int
	blockLen = func(bs []llm.ContentBlock) int {
		total := 0
		for _, b := range bs {
			total += len(b.Text) + len(b.Thinking) + len(b.Input) + len(b.Name)
			total += blockLen(b.Content)
		}
		return total
	}
	for _, m := range req.Messages {
		n += blockLen(m.Content)
	}
	for _, t := range req.Tools {
		n += len(t.Name) + len(t.Description) + len(t.InputSchema)*120
	}
	return n * 2 / 7
}

func (p *resilientProvider) ordered(req llm.CompletionRequest) ([]modelProfileSpec, error) {
	now := p.engine.now()
	est := estimateRequestTokens(req)
	var open, cooling []modelProfileSpec
	for _, spec := range p.specs {
		isOpen, health := p.engine.modelHealthOpen(spec, now)
		if isOpen {
			cooling = append(cooling, spec)
			_ = health
			continue
		}
		open = append(open, spec)
	}
	if len(open) == 0 {
		var parts []string
		for _, spec := range cooling {
			_, h := p.engine.modelHealthOpen(spec, now)
			parts = append(parts, fmt.Sprintf("%s(cooldown_until=%d)", spec.ID, h.CooldownUntil))
		}
		return nil, fmt.Errorf("%w: all profiles are cooling down: %s", ErrNoAvailableModel, strings.Join(parts, ", "))
	}
	// Context-window filter, keeping the largest profiles if none clearly fit.
	var fit []modelProfileSpec
	for _, spec := range open {
		if spec.Info.ContextWindow <= 0 || est <= spec.Info.ContextWindow {
			fit = append(fit, spec)
		}
	}
	if len(fit) == 0 {
		maxWindow := 0
		for _, spec := range open {
			if spec.Info.ContextWindow > maxWindow {
				maxWindow = spec.Info.ContextWindow
			}
		}
		for _, spec := range open {
			if spec.Info.ContextWindow == maxWindow {
				fit = append(fit, spec)
			}
		}
	}
	return fit, nil
}

func (p *resilientProvider) failover(ctx context.Context, req llm.CompletionRequest, from modelProfileSpec, next *modelProfileSpec, attempt int, fail modelFailure) {
	payload := map[string]any{
		"from_profile_id": from.ID, "from_model": from.Info.Model,
		"attempt": attempt, "error_class": fail.Class, "status": fail.Status, "reason": fail.SafeMessage,
	}
	if next != nil {
		payload["to_profile_id"] = next.ID
		payload["to_model"] = next.Info.Model
	}
	p.engine.emitEvent(p.sessionID, p.runID, p.turnID, "model.fallback", payload)
	_ = p.engine.board.AppendAgentAudit(p.sessionID, "model", "model.fallback", from.ID, mustJSON(map[string]any{
		"from_profile_id": from.ID, "to_profile_id": func() string {
			if next != nil {
				return next.ID
			}
			return ""
		}(), "error_class": fail.Class, "status": fail.Status, "attempt": attempt,
	}))
}

func (p *resilientProvider) retryDelay(spec modelProfileSpec, attempt int) time.Duration {
	if spec.Info.RetryIntervalMS > 0 {
		return time.Duration(spec.Info.RetryIntervalMS) * time.Millisecond
	}
	d := 100 * time.Millisecond * time.Duration(1<<min(attempt, 4))
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func maxRetriesFor(spec modelProfileSpec, engine *Engine) int {
	if spec.Fake {
		return 0
	}
	if spec.Env {
		if engine.cfg.ModelMaxRetries < 0 {
			return 0
		}
		return engine.cfg.ModelMaxRetries
	}
	if spec.Info.MaxRetries < 0 {
		return 0
	}
	return spec.Info.MaxRetries
}

func timeoutFor(spec modelProfileSpec) time.Duration {
	if spec.Info.RequestTimeoutMS > 0 {
		return time.Duration(spec.Info.RequestTimeoutMS) * time.Millisecond
	}
	return 120 * time.Second
}

func emitModelFailure(e *Engine, sessionID, runID, turnID string, spec modelProfileSpec, attempt int, fail modelFailure, retrying, failover bool) {
	e.emitEvent(sessionID, runID, turnID, "model.attempt_failed", map[string]any{
		"profile_id": spec.ID, "model": spec.Info.Model, "attempt": attempt,
		"error_class": fail.Class, "status": fail.Status, "retrying": retrying,
		"failover": failover, "reason": fail.SafeMessage,
	})
}

func (p *resilientProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	order, err := p.ordered(req)
	if err != nil {
		return llm.Message{}, "", llm.Usage{}, err
	}
	reqChars := requestChars(req)
	var lastErr error
	var lastFail modelFailure
	overallAttempt := 0
	transferredFrom := ""
	for i, spec := range order {
		retries := maxRetriesFor(spec, p.engine)
		if retries < 0 {
			retries = 0
		}
		for attempt := 0; attempt <= retries; attempt++ {
			if err := ctx.Err(); err != nil {
				return llm.Message{}, "", llm.Usage{}, err
			}
			overallAttempt++
			if err := p.engine.rateLimiterFor(spec).wait(ctx); err != nil {
				return llm.Message{}, "", llm.Usage{}, err
			}
			provider, perr := p.engine.providerForSpecRuntime(spec, p.sessionID, p.runID)
			if perr != nil {
				fail := classifyModelError(ctx, perr)
				lastErr, lastFail = perr, fail
				break
			}
			start := p.engine.now()
			attemptCtx, cancel := context.WithTimeout(ctx, timeoutFor(spec))
			msg, stop, usage, callErr := provider.Complete(attemptCtx, req)
			cancel()
			latency := p.engine.now().Sub(start)
			if callErr == nil && strings.TrimSpace(msg.Text()) == "" && len(msg.ToolUses()) == 0 {
				callErr = errEmptyModelReply
			}
			if callErr == nil {
				p.engine.recordModelUsage(p.sessionID, p.runID, spec, overallAttempt, "ok", "", transferredFrom, start, usage, reqChars, len(msg.Text()))
				p.engine.recordModelSuccess(spec, latency)
				return msg, stop, usage, nil
			}
			fail := classifyModelError(ctx, callErr)
			lastErr, lastFail = callErr, fail
			p.engine.recordModelUsage(p.sessionID, p.runID, spec, overallAttempt, "failed", fail.Class, transferredFrom, start, usage, reqChars, 0)
			if fail.Failover && !fail.Retry {
				p.engine.recordModelFailure(spec, fail, latency)
			} else if fail.Retry {
				p.engine.recordModelFailure(spec, fail, latency)
			} else {
				p.engine.recordModelDeterministicError(spec, fail, latency)
			}
			if ctx.Err() != nil {
				return llm.Message{}, "", llm.Usage{}, ctx.Err()
			}
			if fail.Retry && attempt < retries && !fail.Hard {
				// If the breaker just tripped we still move on rather than hammer.
				if h, _ := p.engine.modelHealthOpen(spec, p.engine.now()); !h {
					emitModelFailure(p.engine, p.sessionID, p.runID, p.turnID, spec, overallAttempt, fail, true, false)
					if werr := sleepContext(ctx, p.retryDelay(spec, attempt)); werr != nil {
						return llm.Message{}, "", llm.Usage{}, werr
					}
					continue
				}
			}
			if !fail.Failover {
				emitModelFailure(p.engine, p.sessionID, p.runID, p.turnID, spec, overallAttempt, fail, false, false)
				return llm.Message{}, "", llm.Usage{}, callErr
			}
			// Move to the next candidate when available; always record why.
			var next *modelProfileSpec
			if i+1 < len(order) {
				next = &order[i+1]
			}
			emitModelFailure(p.engine, p.sessionID, p.runID, p.turnID, spec, overallAttempt, fail, false, next != nil)
			if next != nil {
				p.failover(ctx, req, spec, next, overallAttempt, fail)
				transferredFrom = spec.ID
			}
			break
		}
	}
	if lastErr == nil {
		return llm.Message{}, "", llm.Usage{}, fmt.Errorf("%w", ErrNoAvailableModel)
	}
	if lastFail.Class != "" {
		return llm.Message{}, "", llm.Usage{}, fmt.Errorf("%w: all profiles failed (%s: %s)", ErrNoAvailableModel, lastFail.Class, lastFail.SafeMessage)
	}
	return llm.Message{}, "", llm.Usage{}, fmt.Errorf("%w: %v", ErrNoAvailableModel, lastErr)
}

func (p *resilientProvider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		order, err := p.ordered(req)
		if err != nil {
			yield(llm.StreamEvent{}, err)
			return
		}
		reqChars := requestChars(req)
		var lastFail modelFailure
		overallAttempt := 0
		transferredFrom := ""
		for i, spec := range order {
			retries := maxRetriesFor(spec, p.engine)
			if retries < 0 {
				retries = 0
			}
			for attempt := 0; attempt <= retries; attempt++ {
				if err := ctx.Err(); err != nil {
					yield(llm.StreamEvent{}, err)
					return
				}
				overallAttempt++
				if err := p.engine.rateLimiterFor(spec).wait(ctx); err != nil {
					yield(llm.StreamEvent{}, err)
					return
				}
				provider, perr := p.engine.providerForSpecRuntime(spec, p.sessionID, p.runID)
				if perr != nil {
					lastFail = classifyModelError(ctx, perr)
					break
				}
				start := p.engine.now()
				attemptCtx, cancel := context.WithTimeout(ctx, timeoutFor(spec))
				committed := false
				var pending []llm.StreamEvent
				var usage llm.Usage
				respChars := 0
				stopped := false
				var streamErr error
				for ev, err := range provider.Stream(attemptCtx, req) {
					if err != nil {
						streamErr = err
						break
					}
					if ev.Type == llm.SEMessageStart && !committed {
						pending = append(pending, ev)
						continue
					}
					if !committed {
						for _, pe := range pending {
							if !yield(pe, nil) {
								cancel()
								return
							}
						}
						pending = nil
						committed = true
					}
					switch ev.Type {
					case llm.SEMessageDelta:
						usage.Add(ev.Usage)
						if ev.StopReason != "" {
							stopped = true
						}
					case llm.SETextDelta, llm.SEThinkingDelta, llm.SEToolInputJSON:
						respChars += len(ev.Text)
					case llm.SEMessageStop:
						// A terminal event without finish_reason is not proof of a
						// complete response; require StopReason from message_delta so a
						// dropped/flaky stream cannot silently pass as success.
					}
					if !yield(ev, nil) {
						cancel()
						return
					}
				}
				cancel()
				latency := p.engine.now().Sub(start)
				if streamErr == nil && !stopped {
					if !committed {
						streamErr = errEmptyModelReply
					} else {
						streamErr = errStreamInterrupted
					}
				}
				if streamErr == nil {
					if !committed {
						// Empty stream with no events at all.
						if !stopped {
							streamErr = errEmptyModelReply
						}
					}
				}
				if streamErr == nil {
					p.engine.recordModelUsage(p.sessionID, p.runID, spec, overallAttempt, "ok", "", transferredFrom, start, usage, reqChars, respChars)
					p.engine.recordModelSuccess(spec, latency)
					return
				}
				committedForFailure := committed
				fail := classifyModelError(ctx, streamErr)
				status := "failed"
				if committedForFailure {
					status = "stream_error"
				}
				p.engine.recordModelUsage(p.sessionID, p.runID, spec, overallAttempt, status, fail.Class, transferredFrom, start, usage, reqChars, respChars)
				if committedForFailure {
					p.engine.recordModelDeterministicError(spec, fail, latency)
					emitModelFailure(p.engine, p.sessionID, p.runID, p.turnID, spec, overallAttempt, fail, false, false)
					yield(llm.StreamEvent{}, streamErr)
					return
				}
				lastFail = fail
				if fail.Failover && !fail.Retry {
					p.engine.recordModelFailure(spec, fail, latency)
				} else if fail.Retry {
					p.engine.recordModelFailure(spec, fail, latency)
				} else {
					p.engine.recordModelDeterministicError(spec, fail, latency)
				}
				if ctx.Err() != nil {
					yield(llm.StreamEvent{}, ctx.Err())
					return
				}
				if fail.Retry && attempt < retries && !fail.Hard {
					if h, _ := p.engine.modelHealthOpen(spec, p.engine.now()); !h {
						emitModelFailure(p.engine, p.sessionID, p.runID, p.turnID, spec, overallAttempt, fail, true, false)
						if werr := sleepContext(ctx, p.retryDelay(spec, attempt)); werr != nil {
							yield(llm.StreamEvent{}, werr)
							return
						}
						continue
					}
				}
				if !fail.Failover {
					emitModelFailure(p.engine, p.sessionID, p.runID, p.turnID, spec, overallAttempt, fail, false, false)
					yield(llm.StreamEvent{}, streamErr)
					return
				}
				var next *modelProfileSpec
				if i+1 < len(order) {
					next = &order[i+1]
				}
				emitModelFailure(p.engine, p.sessionID, p.runID, p.turnID, spec, overallAttempt, fail, false, next != nil)
				if next != nil {
					p.failover(ctx, req, spec, next, overallAttempt, fail)
					transferredFrom = spec.ID
				}
				break
			}
		}
		if lastFail.Class != "" {
			yield(llm.StreamEvent{}, fmt.Errorf("%w: all profiles failed (%s: %s)", ErrNoAvailableModel, lastFail.Class, lastFail.SafeMessage))
			return
		}
		yield(llm.StreamEvent{}, fmt.Errorf("%w", ErrNoAvailableModel))
	}
}

// ---- probes: connection test, model discovery, thinking effort ----

func (e *Engine) probeProfile(ctx context.Context, profileID string) (map[string]any, error) {
	spec, err := e.resolveProfileSpec(profileID)
	if err != nil {
		return nil, err
	}
	provider, err := e.providerForSpec(spec)
	if err != nil {
		return nil, err
	}
	start := e.now()
	probeCtx, cancel := context.WithTimeout(ctx, minDuration(timeoutFor(spec), 60*time.Second))
	defer cancel()
	req := llm.CompletionRequest{
		System:    []string{"You are a connection probe. Reply with OK."},
		Messages:  []llm.Message{llm.UserText("Reply with OK.")},
		MaxTokens: 32,
	}
	msg, stop, usage, callErr := provider.Complete(probeCtx, req)
	latency := e.now().Sub(start)
	if callErr != nil {
		fail := classifyModelError(ctx, callErr)
		e.recordModelFailure(spec, fail, latency)
		return map[string]any{
			"ok": false, "profile_id": spec.ID, "model": spec.Info.Model, "error_class": fail.Class,
			"status": fail.Status, "message": fail.SafeMessage, "latency_ms": latency.Milliseconds(),
		}, nil
	}
	e.recordModelSuccess(spec, latency)
	return map[string]any{
		"ok": true, "profile_id": spec.ID, "model": spec.Info.Model, "reply": truncateText(msg.Text(), 80),
		"stop_reason": stop, "latency_ms": latency.Milliseconds(),
		"usage": usage, "effort": e.verifiedEffort(spec),
	}, nil
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func (e *Engine) probeEffort(ctx context.Context, profileID, effort, thinking string) (blackboard.AgentEffortProbe, error) {
	spec, err := e.resolveProfileSpec(profileID)
	if err != nil {
		return blackboard.AgentEffortProbe{}, err
	}
	effort = strings.TrimSpace(effort)
	thinking = strings.TrimSpace(thinking)
	if thinking == "" {
		thinking = spec.Info.ThinkingType
	}
	probe := blackboard.AgentEffortProbe{
		ProfileID: spec.ID, Format: spec.Info.Format, Model: spec.Info.Model, KeyHash: spec.KeyHash,
		Effort: effort, ThinkingType: thinking,
	}
	if spec.Fake {
		probe.Supported = true
		probe.Detail = "fake provider accepts any effort"
		_ = e.board.UpsertAgentEffortProbe(probe)
		return probe, nil
	}
	provider, err := e.providerForSpecOptions(spec, effort, thinking)
	if err != nil {
		return probe, err
	}
	start := e.now()
	probeCtx, cancel := context.WithTimeout(ctx, minDuration(timeoutFor(spec), 60*time.Second))
	defer cancel()
	req := llm.CompletionRequest{
		System:    []string{"You are a reasoning capability probe. Reply with OK."},
		Messages:  []llm.Message{llm.UserText("Reply with OK.")},
		MaxTokens: 16,
	}
	_, _, _, callErr := provider.Complete(probeCtx, req)
	latency := e.now().Sub(start)
	if callErr == nil {
		probe.Supported = true
		probe.Detail = fmt.Sprintf("accepted in %dms", latency.Milliseconds())
	} else {
		fail := classifyModelError(ctx, callErr)
		probe.Supported = false
		probe.Detail = fail.Class + ": " + fail.SafeMessage
	}
	_ = e.board.UpsertAgentEffortProbe(probe)
	return probe, nil
}

func (e *Engine) discoverModels(ctx context.Context, profileID string) ([]string, error) {
	spec, err := e.resolveProfileSpec(profileID)
	if err != nil {
		return nil, err
	}
	if spec.Fake {
		return []string{spec.Info.Model}, nil
	}
	baseURL := strings.TrimRight(strings.TrimSpace(spec.Info.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.deepseek.com"
	}
	format, _ := normFormat(spec.Info.Format)
	candidates := []string{baseURL + "/models"}
	if format == llm.FormatOpenAI || format == llm.FormatOpenAIResponses {
		if !strings.HasSuffix(baseURL, "/v1") {
			candidates = append(candidates, baseURL+"/v1/models")
		}
	} else if format == llm.FormatAnthropic {
		if !strings.HasSuffix(baseURL, "/v1") {
			candidates = append(candidates, baseURL+"/v1/models")
		}
		candidates = []string{baseURL + "/models", baseURL + "/v1/models"}
	}
	client := e.modelHTTPClient(spec, "", "", false)
	client.Timeout = 20 * time.Second
	var lastErr error
	for _, endpoint := range candidates {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Accept", "application/json")
		switch format {
		case llm.FormatAnthropic:
			req.Header.Set("x-api-key", spec.APIKey)
			req.Header.Set("anthropic-version", "2023-06-01")
		default:
			req.Header.Set("Authorization", "Bearer "+spec.APIKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("discover status %d", resp.StatusCode)
			continue
		}
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
			Models []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"models"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			lastErr = err
			continue
		}
		models := make([]string, 0, len(parsed.Data)+len(parsed.Models))
		seen := map[string]bool{}
		for _, item := range parsed.Data {
			id := strings.TrimSpace(item.ID)
			if id != "" && !seen[id] {
				seen[id] = true
				models = append(models, id)
			}
		}
		for _, item := range parsed.Models {
			id := strings.TrimSpace(item.ID)
			if id == "" {
				id = strings.TrimSpace(item.Name)
			}
			if id != "" && !seen[id] {
				seen[id] = true
				models = append(models, id)
			}
		}
		if len(models) > 0 {
			return models, nil
		}
		lastErr = errors.New("model discovery returned no models")
	}
	if lastErr == nil {
		lastErr = errors.New("model discovery failed")
	}
	return nil, lastErr
}

func sha256HexStringLocal(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

var _ = math.MaxInt
