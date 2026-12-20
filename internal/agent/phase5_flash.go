package agent

// DeepSeek Flash protocol integrity adapters. Adapted from prtseek v2.1.0
// agent/flash_provider.go, agent/flash_provider_stream.go,
// agent/flash_responses.go and agent/flash_responses_stream.go (AGPL-3.0);
// rewritten for Cobble's llm.Config/Provider and provider pool. The adapters
// buffer executable tool events until a complete, finish_reason-validated
// response, reject unpaired/truncated tool history, and replay authentic
// reasoning state across cold Responses turns.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/transcript"
)

// FlashCapabilities describes documented DeepSeek Flash limits. These are API
// limits, not a guarantee about the local deployment.
type FlashCapabilities struct {
	WorkingContextTokens int      `json:"working_context_tokens"`
	MaxOutputTokens      int      `json:"max_output_tokens"`
	DefaultThinking      bool     `json:"default_thinking"`
	ReasoningEfforts     []string `json:"reasoning_efforts"`
	Source               string   `json:"source"`
}

// isDeepSeekFlashModel recognizes documented aliases (and Cobble's default
// deepseek-v4.1-flash), not every model containing "deepseek".
func isDeepSeekFlashModel(model string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	model = strings.TrimPrefix(model, "deepseek/")
	switch model {
	case "deepseek-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash-1017", "deepseek-v4-flash":
		return true
	}
	return false
}

func FlashModelCapabilities(model string) (FlashCapabilities, bool) {
	if !isDeepSeekFlashModel(model) {
		return FlashCapabilities{}, false
	}
	return FlashCapabilities{
		WorkingContextTokens: 128000, MaxOutputTokens: 393216, DefaultThinking: true,
		ReasoningEfforts: []string{"low", "high", "max"},
		Source:           "https://api-docs.deepseek.com/api/create-chat-completion",
	}, true
}

// FlashProtocolError is deterministic: replaying malformed history or accepting
// partially generated tool arguments cannot repair it.
type FlashProtocolError struct {
	Code   string
	Detail string
}

func (e *FlashProtocolError) Error() string {
	return "DeepSeek 会话完整性错误 [" + e.Code + "]: " + e.Detail
}

func flashError(code, detail string) error { return &FlashProtocolError{Code: code, Detail: detail} }

type flashConfig struct {
	ThinkingType    string
	ReasoningEffort string
}

type flashProvider struct {
	base       llm.Provider
	cfg        flashConfig
	mu         sync.Mutex
	cache      map[string]string
	cacheOrder []string
	cacheBytes int
}

func newFlashProvider(base llm.Provider, cfg flashConfig) *flashProvider {
	return &flashProvider{base: base, cfg: cfg, cache: make(map[string]string)}
}

func (p *flashProvider) thinking(req llm.CompletionRequest) bool {
	mode := p.cfg.ThinkingType
	if req.Thinking != "" {
		mode = req.Thinking
	}
	return mode != "disabled"
}

func flashReasoning(m llm.Message) string {
	var b strings.Builder
	for _, block := range m.Content {
		if block.Type == llm.BlockThinking {
			b.WriteString(block.Thinking)
		}
	}
	value := b.String()
	if strings.TrimSpace(value) == "" || strings.TrimSpace(value) == "(reasoning elided by context compaction)" {
		return ""
	}
	return value
}

func flashIdentity(ctx context.Context, m llm.Message) string {
	sid := transcript.SessionIDFrom(ctx)
	if sid == "" {
		return ""
	}
	clean := llm.Message{Role: m.Role}
	for _, b := range m.Content {
		if b.Type != llm.BlockThinking {
			clean.Content = append(clean.Content, b)
		}
	}
	data, _ := json.Marshal(clean)
	hash := sha256.Sum256(data)
	return sid + ":" + hex.EncodeToString(hash[:])
}

func (p *flashProvider) remember(ctx context.Context, m llm.Message) {
	if len(m.ToolUses()) == 0 {
		return
	}
	key, reasoning := flashIdentity(ctx, m), flashReasoning(m)
	if key == "" || reasoning == "" || len(reasoning) > 2*1024*1024 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.cache[key]; exists {
		return
	}
	p.cache[key] = reasoning
	p.cacheOrder = append(p.cacheOrder, key)
	p.cacheBytes += len(reasoning)
	for len(p.cacheOrder) > 256 || p.cacheBytes > 16*1024*1024 {
		old := p.cacheOrder[0]
		p.cacheOrder = p.cacheOrder[1:]
		p.cacheBytes -= len(p.cache[old])
		delete(p.cache, old)
	}
}

func (p *flashProvider) prepare(ctx context.Context, req llm.CompletionRequest) (llm.CompletionRequest, error) {
	if req.MaxTokens < 0 || req.MaxTokens > 393216 {
		return req, flashError("output_budget", "max_tokens 必须为 1..393216，或 0 使用模型默认值")
	}
	if p.thinking(req) {
		req.Temperature = nil
	}
	req.Messages = append([]llm.Message(nil), req.Messages...)
	pending := map[string]bool{}
	seen := map[string]bool{}
	for i, m := range req.Messages {
		if m.Role == llm.RoleAssistant {
			if len(pending) != 0 {
				return req, flashError("unanswered_tool", "历史工具调用缺少结果；请从完整检查点恢复，不要重复执行已有副作用")
			}
			uses := m.ToolUses()
			for _, block := range m.Content {
				if block.Type == llm.BlockThinking && strings.TrimSpace(block.Thinking) == "(reasoning elided by context compaction)" {
					return req, flashError("synthetic_reasoning", "历史含旧 SDK 生成的思考占位，不能作为原始模型思考回传")
				}
			}
			for _, call := range uses {
				if err := validateFlashTool(call); err != nil {
					return req, err
				}
				if seen[call.ID] {
					return req, flashError("duplicate_tool_id", "历史中有重复的工具调用 ID")
				}
				pending[call.ID], seen[call.ID] = true, true
			}
			if len(uses) > 0 && len(req.Tools) > 0 && p.thinking(req) && flashReasoning(m) == "" {
				key := flashIdentity(ctx, m)
				p.mu.Lock()
				reasoning := p.cache[key]
				p.mu.Unlock()
				if reasoning != "" {
					blocks := make([]llm.ContentBlock, 0, len(m.Content)+1)
					blocks = append(blocks, llm.ContentBlock{Type: llm.BlockThinking, Thinking: reasoning})
					req.Messages[i].Content = append(blocks, m.Content...)
				}
			}
			continue
		}
		for _, b := range m.Content {
			if b.Type == llm.BlockToolResult {
				if !pending[b.ToolUseID] {
					return req, flashError("orphan_tool_result", "工具结果没有对应的待完成调用，或被重复写入")
				}
				delete(pending, b.ToolUseID)
			}
		}
	}
	if len(pending) != 0 {
		return req, flashError("unanswered_tool", "请求中包含没有结果的工具调用；请先恢复原工具状态")
	}
	return req, nil
}

func validateFlashTool(b llm.ContentBlock) error {
	if b.ID == "" || b.Name == "" {
		return flashError("incomplete_tool", "工具调用缺少 ID 或名称")
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(b.Input, &args); err != nil || args == nil {
		return flashError("invalid_arguments", "工具参数必须是完整 JSON 对象，拒绝替换为默认空参数")
	}
	return nil
}

func validateFlashResponse(msg llm.Message, stop string) error {
	uses := msg.ToolUses()
	if len(uses) == 0 {
		return nil
	}
	if stop != "tool_use" && stop != "end_turn" && stop != "tool_calls" && stop != "stop" {
		return flashError("truncated_tool", "模型工具回复未完整结束（"+stop+"）；本次工具没有执行")
	}
	seen := map[string]bool{}
	for _, call := range uses {
		if err := validateFlashTool(call); err != nil {
			return err
		}
		if seen[call.ID] {
			return flashError("duplicate_tool_id", "同一回复包含重复工具调用 ID")
		}
		seen[call.ID] = true
	}
	return nil
}

func (p *flashProvider) validateResponse(req llm.CompletionRequest, msg llm.Message, stop string) error {
	if err := validateFlashResponse(msg, stop); err != nil {
		return err
	}
	for _, block := range msg.Content {
		if block.Type == llm.BlockThinking && strings.TrimSpace(block.Thinking) == "(reasoning elided by context compaction)" {
			return flashError("synthetic_reasoning", "工具回复包含思考占位文本；本次工具未执行")
		}
	}
	return nil
}

func (p *flashProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	if p.base == nil {
		return llm.Message{}, "", llm.Usage{}, flashError("unavailable", "Flash provider base is not configured")
	}
	req, err := p.prepare(ctx, req)
	if err != nil {
		return llm.Message{}, "", llm.Usage{}, err
	}
	msg, stop, usage, err := p.base.Complete(ctx, req)
	if err == nil {
		err = p.validateResponse(req, msg, stop)
	}
	if err != nil {
		return llm.Message{}, stop, usage, err
	}
	p.remember(ctx, msg)
	return msg, stop, usage, nil
}

func (p *flashProvider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		if p.base == nil {
			yield(llm.StreamEvent{}, flashError("unavailable", "Flash provider base is not configured"))
			return
		}
		req, err := p.prepare(ctx, req)
		if err != nil {
			yield(llm.StreamEvent{}, err)
			return
		}
		acc := llm.NewAccumulator()
		var tools, terminal []llm.StreamEvent
		for ev, err := range p.base.Stream(ctx, req) {
			if err != nil {
				yield(llm.StreamEvent{}, err)
				return
			}
			acc.Add(ev)
			switch ev.Type {
			case llm.SEToolUseStart, llm.SEToolInputJSON:
				tools = append(tools, ev)
			case llm.SEMessageDelta, llm.SEMessageStop:
				terminal = append(terminal, ev)
			default:
				if !yield(ev, nil) {
					return
				}
			}
		}
		msg := acc.Message()
		if acc.StopReason == "" {
			yield(llm.StreamEvent{}, flashError("incomplete_stream", "SSE 缺少 finish_reason；未执行任何缓冲的工具调用"))
			return
		}
		if err := p.validateResponse(req, msg, acc.StopReason); err != nil {
			yield(llm.StreamEvent{}, err)
			return
		}
		p.remember(ctx, msg)
		for _, ev := range append(tools, terminal...) {
			if !yield(ev, nil) {
				return
			}
		}
	}
}

// ---- Flash SSE transport: serialize indexed tool calls ----

type flashStreamTransport struct{ base http.RoundTripper }

func (t flashStreamTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		data, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
		var body map[string]json.RawMessage
		if json.Unmarshal(data, &body) == nil {
			var messages []map[string]json.RawMessage
			if json.Unmarshal(body["messages"], &messages) == nil {
				changed := false
				for _, m := range messages {
					var value string
					_ = json.Unmarshal(m["reasoning_content"], &value)
					var role string
					_ = json.Unmarshal(m["role"], &role)
					missingToolReasoning := role == "assistant" && len(m["tool_calls"]) > 0 && (len(m["reasoning_content"]) == 0 || string(m["reasoning_content"]) == "null")
					if value == "(reasoning elided by context compaction)" || missingToolReasoning {
						m["reasoning_content"] = json.RawMessage(`""`)
						changed = true
					}
				}
				if changed {
					body["messages"], _ = json.Marshal(messages)
					data, _ = json.Marshal(body)
				}
			}
		}
		req = req.Clone(req.Context())
		req.Body = io.NopCloser(bytes.NewReader(data))
		req.ContentLength = int64(len(data))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	resp, err := base.RoundTrip(req)
	if err != nil || resp == nil || resp.StatusCode != http.StatusOK ||
		!strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		return resp, err
	}
	resp.Body = newFlashSSEBody(resp.Body)
	resp.ContentLength = -1
	resp.Header.Del("Content-Length")
	return resp, nil
}

const flashStreamLimit = 4 * 1024 * 1024

type FlashRemoteError struct {
	Status int
	Code   string
}

func (e *FlashRemoteError) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("DeepSeek SSE: status %d: %s", e.Status, e.Code)
	}
	return "DeepSeek SSE: " + e.Code
}

func flashRemoteError(raw json.RawMessage) error {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	status := 0
	for _, key := range []string{"status", "status_code", "code"} {
		var n int
		if json.Unmarshal(fields[key], &n) != nil {
			var text string
			_ = json.Unmarshal(fields[key], &text)
			n, _ = strconv.Atoi(text)
		}
		if n >= 400 && n <= 599 {
			status = n
			break
		}
	}
	s := strings.ToLower(string(raw))
	code := "remote_stream_error"
	if status != 0 {
		if status == 402 {
			code = "insufficient_quota"
		}
		return &FlashRemoteError{Status: status, Code: code}
	}
	if isQuotaMessage(s) {
		code = "insufficient_quota"
	} else {
		switch {
		case strings.Contains(s, "context_length") || strings.Contains(s, "maximum context") || strings.Contains(s, "context length"):
			status, code = 413, "context_length_exceeded"
		case strings.Contains(s, "invalid_api_key") || strings.Contains(s, "authentication"):
			status, code = 401, "authentication_error"
		case strings.Contains(s, "invalid_request"):
			status, code = 400, "invalid_request_error"
		case strings.Contains(s, "permission_denied"):
			status, code = 403, "permission_denied"
		case strings.Contains(s, "rate_limit"):
			status, code = 429, "rate_limit_exceeded"
		case strings.Contains(s, "overload"):
			status, code = 503, "overloaded_error"
		}
	}
	return &FlashRemoteError{Status: status, Code: code}
}

type flashWireTool struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type flashSSEBody struct {
	body     io.ReadCloser
	scanner  *bufio.Scanner
	out      bytes.Buffer
	tools    map[int]*flashWireTool
	toolSize int
	finished bool
	err      error
}

func newFlashSSEBody(body io.ReadCloser) *flashSSEBody {
	scan := bufio.NewScanner(body)
	scan.Buffer(make([]byte, 64*1024), flashStreamLimit)
	return &flashSSEBody{body: body, scanner: scan, tools: make(map[int]*flashWireTool)}
}

func (b *flashSSEBody) Close() error { return b.body.Close() }

func (b *flashSSEBody) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	for b.out.Len() == 0 && b.err == nil {
		b.err = b.next()
	}
	if b.out.Len() > 0 {
		return b.out.Read(dst)
	}
	return 0, b.err
}

func (b *flashSSEBody) next() error {
	var data strings.Builder
	for b.scanner.Scan() {
		line := strings.TrimSuffix(b.scanner.Text(), "\r")
		if line == "" {
			if data.Len() == 0 {
				continue
			}
			return b.transform(strings.TrimSuffix(data.String(), "\n"))
		}
		if strings.HasPrefix(line, "data:") {
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			data.WriteByte('\n')
			if data.Len() > flashStreamLimit {
				return flashError("oversize_frame", "SSE 单帧超过本地 4 MiB 限制")
			}
		}
	}
	if err := b.scanner.Err(); err != nil {
		return err
	}
	if data.Len() > 0 {
		return b.transform(strings.TrimSuffix(data.String(), "\n"))
	}
	if len(b.tools) > 0 && !b.finished {
		return flashError("truncated_tool", "SSE 在工具参数完成前断开；工具未执行")
	}
	return io.EOF
}

func (b *flashSSEBody) transform(data string) error {
	if strings.TrimSpace(data) == "[DONE]" {
		if len(b.tools) > 0 && !b.finished {
			return flashError("truncated_tool", "SSE 没有工具完成标记；工具未执行")
		}
		b.out.WriteString("data: [DONE]\n\n")
		return nil
	}
	var frame map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &frame); err != nil {
		return flashError("invalid_frame", "无法解析 SSE JSON 帧")
	}
	if raw := frame["error"]; len(raw) > 0 && string(raw) != "null" {
		return flashRemoteError(raw)
	}
	var choices []map[string]json.RawMessage
	if err := json.Unmarshal(frame["choices"], &choices); err != nil {
		return flashError("invalid_frame", "SSE choices 不是有效数组")
	}
	if len(choices) == 0 {
		b.emit(data)
		return nil
	}
	choice := choices[0]
	var delta map[string]json.RawMessage
	if len(choice["delta"]) > 0 && string(choice["delta"]) != "null" {
		if err := json.Unmarshal(choice["delta"], &delta); err != nil {
			return flashError("invalid_frame", "SSE delta 不是有效对象")
		}
	}
	if delta == nil {
		delta = make(map[string]json.RawMessage)
	}
	var fragments []flashWireTool
	if raw := delta["tool_calls"]; len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &fragments); err != nil {
			return flashError("invalid_tool_frame", "无法解析工具调用片段")
		}
	}
	delete(delta, "tool_calls")
	for _, frag := range fragments {
		if b.finished || frag.Index < 0 || frag.Index > 1024 {
			return flashError("invalid_tool_index", "工具调用片段序号或顺序无效")
		}
		call := b.tools[frag.Index]
		if call == nil {
			call = &flashWireTool{Index: frag.Index, Type: "function"}
			b.tools[frag.Index] = call
		}
		if frag.ID != "" {
			if call.ID != "" && call.ID != frag.ID {
				return flashError("changed_tool_id", "同一工具序号在流中更换了调用 ID")
			}
			call.ID = frag.ID
		}
		if frag.Type != "" && frag.Type != "function" {
			return flashError("invalid_tool_type", "收到非 function 工具调用")
		}
		call.Function.Name += frag.Function.Name
		call.Function.Arguments += frag.Function.Arguments
		b.toolSize += len(frag.Function.Name) + len(frag.Function.Arguments) + len(frag.ID)
		if b.toolSize > flashStreamLimit {
			return flashError("oversize_tool", "工具调用数据超过本地 4 MiB 限制")
		}
	}
	var stop string
	_ = json.Unmarshal(choice["finish_reason"], &stop)
	if stop != "" {
		if len(b.tools) > 0 {
			if stop != "tool_calls" && stop != "stop" {
				return flashError("truncated_tool", "模型在工具参数生成完成前结束（"+stop+"）；工具未执行")
			}
			indexes := make([]int, 0, len(b.tools))
			for index := range b.tools {
				indexes = append(indexes, index)
			}
			sort.Ints(indexes)
			complete := make([]flashWireTool, 0, len(indexes))
			seen := map[string]bool{}
			for _, index := range indexes {
				call := b.tools[index]
				if err := validateFlashTool(llm.ContentBlock{ID: call.ID, Name: call.Function.Name, Input: json.RawMessage(call.Function.Arguments)}); err != nil {
					return err
				}
				if seen[call.ID] {
					return flashError("duplicate_tool_id", "回复中有重复的工具调用 ID")
				}
				seen[call.ID] = true
				complete = append(complete, *call)
			}
			encoded, _ := json.Marshal(complete)
			delta["tool_calls"] = encoded
			b.tools = make(map[int]*flashWireTool)
		}
		b.finished = true
	}
	encoded, _ := json.Marshal(delta)
	choice["delta"] = encoded
	encoded, _ = json.Marshal(choices)
	frame["choices"] = encoded
	encoded, _ = json.Marshal(frame)
	b.emit(string(encoded))
	return nil
}

func (b *flashSSEBody) emit(data string) {
	b.out.WriteString("data: ")
	b.out.WriteString(data)
	b.out.WriteString("\n\n")
}

// ---- Flash Responses adapter (stateless; reasoning item replay) ----

const flashResponsesLimit = 32 * 1024 * 1024
const flashResponsesSignature = "cobble:deepseek-responses:v1:"
const legacyFlashResponsesSignature = "prtseek:deepseek-responses:v1:"

type flashResponsesProvider struct {
	cfg       llm.Config
	client    *http.Client
	integrity *flashProvider
}

func newFlashResponsesProvider(cfg llm.Config, client *http.Client) (*flashResponsesProvider, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.deepseek.com"
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("invalid DeepSeek Responses base URL")
	}
	if cfg.APIKey == "" {
		cfg.APIKey = os.Getenv("OPENAI_API_KEY")
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &flashResponsesProvider{cfg: cfg, client: client, integrity: newFlashProvider(nil, flashConfig{ThinkingType: cfg.ThinkingType, ReasoningEffort: cfg.ReasoningEffort})}, nil
}

type flashResponsePart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type flashResponseItem struct {
	Type      string              `json:"type"`
	ID        string              `json:"id,omitempty"`
	Status    string              `json:"status,omitempty"`
	Role      string              `json:"role,omitempty"`
	Content   []flashResponsePart `json:"content,omitempty"`
	CallID    string              `json:"call_id,omitempty"`
	Name      string              `json:"name,omitempty"`
	Arguments string              `json:"arguments,omitempty"`
}

type flashResponseEnvelope struct {
	Status     string            `json:"status"`
	Output     []json.RawMessage `json:"output"`
	Error      json.RawMessage   `json:"error"`
	Incomplete *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Usage struct {
		Input   int `json:"input_tokens"`
		Output  int `json:"output_tokens"`
		Details struct {
			Cached int `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	} `json:"usage"`
}

type flashReasoningState struct {
	Hash  string            `json:"sha256"`
	Items []json.RawMessage `json:"items"`
}

func flashTextHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func flashEncodeReasoning(text string, items []json.RawMessage) string {
	data, _ := json.Marshal(flashReasoningState{Hash: flashTextHash(text), Items: items})
	return flashResponsesSignature + base64.RawStdEncoding.EncodeToString(data)
}

func flashReplayReasoning(b llm.ContentBlock) ([]json.RawMessage, error) {
	encoded, known := strings.CutPrefix(b.Signature, flashResponsesSignature)
	if !known {
		encoded, known = strings.CutPrefix(b.Signature, legacyFlashResponsesSignature)
	}
	if known {
		data, err := base64.RawStdEncoding.DecodeString(encoded)
		var state flashReasoningState
		if err != nil || len(data) > flashResponsesLimit || json.Unmarshal(data, &state) != nil || state.Hash != flashTextHash(b.Thinking) {
			return nil, flashError("reasoning_state", "Responses 思考原文与保存的协议状态不匹配")
		}
		var text strings.Builder
		for _, raw := range state.Items {
			var item flashResponseItem
			if json.Unmarshal(raw, &item) != nil || item.Type != "reasoning" {
				return nil, flashError("reasoning_state", "Responses 思考状态包含无效 item")
			}
			for _, part := range item.Content {
				if part.Type == "reasoning_text" {
					text.WriteString(part.Text)
				}
			}
		}
		if text.String() != b.Thinking {
			return nil, flashError("reasoning_state", "Responses 保存的 item 内容与原始思考不一致")
		}
		return state.Items, nil
	}
	if b.Thinking == "" {
		return nil, nil
	}
	raw, _ := json.Marshal(flashResponseItem{Type: "reasoning", Content: []flashResponsePart{{Type: "reasoning_text", Text: b.Thinking}}})
	return []json.RawMessage{raw}, nil
}

func (p *flashResponsesProvider) request(ctx context.Context, req llm.CompletionRequest, stream bool) ([]byte, llm.CompletionRequest, error) {
	mode := p.cfg.ThinkingType
	if req.Thinking != "" {
		mode = req.Thinking
	}
	effort := p.cfg.ReasoningEffort
	if mode == "disabled" {
		effort = "none"
	} else if mode == "enabled" && (effort == "" || effort == "none") {
		effort = "high"
	}
	if effort == "none" {
		req.Thinking = "disabled"
	}
	req, err := p.integrity.prepare(ctx, req)
	if err != nil {
		return nil, req, err
	}
	input := []json.RawMessage{}
	for _, m := range req.Messages {
		for _, b := range m.Content {
			var value any
			switch b.Type {
			case llm.BlockThinking:
				items, err := flashReplayReasoning(b)
				if err != nil {
					return nil, req, err
				}
				input = append(input, items...)
				continue
			case llm.BlockText:
				if b.Text == "" {
					continue
				}
				value = map[string]any{"role": m.Role, "content": b.Text}
			case llm.BlockToolUse:
				value = map[string]any{"type": "function_call", "call_id": b.ID, "name": b.Name, "arguments": string(b.Input)}
			case llm.BlockToolResult:
				var text strings.Builder
				for _, part := range b.Content {
					if part.Type == llm.BlockText {
						text.WriteString(part.Text)
					} else {
						return nil, req, flashError("unsupported_content", "当前 Responses 适配器无法编码该工具结果内容；附件未发送，请使用支持该类型的输入通道")
					}
				}
				value = map[string]any{"type": "function_call_output", "call_id": b.ToolUseID, "output": text.String()}
			default:
				return nil, req, flashError("unsupported_content", "当前 Responses 适配器无法编码该消息内容；附件未发送，请使用支持该类型的输入通道")
			}
			raw, _ := json.Marshal(value)
			input = append(input, raw)
		}
	}
	body := map[string]any{"model": p.cfg.Model, "input": input, "stream": stream, "store": false}
	if len(req.System) > 0 {
		body["instructions"] = strings.Join(req.System, "\n\n")
	}
	if req.MaxTokens > 0 {
		body["max_output_tokens"] = req.MaxTokens
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	if effort != "" {
		body["reasoning"] = map[string]string{"effort": effort}
	}
	if len(req.Tools) > 0 {
		var list []any
		for _, t := range req.Tools {
			list = append(list, map[string]any{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.InputSchema})
		}
		body["tools"] = list
	}
	data, err := json.Marshal(body)
	return data, req, err
}

func (p *flashResponsesProvider) do(ctx context.Context, data []byte, stream bool) (*http.Response, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.cfg.BaseURL, "/")+"/responses", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	if stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	} else {
		httpReq.Header.Set("Accept", "application/json")
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var envelope struct {
		Error json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(raw, &envelope)
	remote := flashRemoteError(envelope.Error)
	if typed, ok := remote.(*FlashRemoteError); ok {
		typed.Status = resp.StatusCode
		if resp.StatusCode == 402 {
			typed.Code = "insufficient_quota"
		}
	}
	return nil, remote
}

func decodeFlashResponse(raw []byte) (llm.Message, string, llm.Usage, error) {
	var r flashResponseEnvelope
	if json.Unmarshal(raw, &r) != nil {
		return llm.Message{}, "", llm.Usage{}, flashError("invalid_response", "Responses JSON 无效")
	}
	usage := llm.Usage{InputTokens: r.Usage.Input, OutputTokens: r.Usage.Output, CacheReadTokens: r.Usage.Details.Cached}
	if len(r.Error) > 0 && string(r.Error) != "null" {
		return llm.Message{}, "", usage, flashRemoteError(r.Error)
	}
	stop := "end_turn"
	switch r.Status {
	case "completed":
	case "incomplete":
		stop = "max_tokens"
	default:
		return llm.Message{}, "", usage, flashError("incomplete_response", "Responses 缺少有效终态")
	}
	msg := llm.Message{Role: llm.RoleAssistant}
	for _, rawItem := range r.Output {
		var item flashResponseItem
		if json.Unmarshal(rawItem, &item) != nil {
			return llm.Message{}, stop, usage, flashError("invalid_item", "Responses output item 无效")
		}
		switch item.Type {
		case "reasoning":
			var text strings.Builder
			for _, part := range item.Content {
				if part.Type == "reasoning_text" {
					text.WriteString(part.Text)
				}
			}
			msg.Content = append(msg.Content, llm.ContentBlock{Type: llm.BlockThinking, Thinking: text.String(), Signature: flashEncodeReasoning(text.String(), []json.RawMessage{rawItem})})
		case "message":
			for _, part := range item.Content {
				if part.Type == "output_text" && part.Text != "" {
					msg.Content = append(msg.Content, llm.TextBlock(part.Text))
				}
			}
		case "function_call":
			if item.Status != "" && item.Status != "completed" {
				return llm.Message{}, stop, usage, flashError("truncated_tool", "Responses 工具 item 未完成")
			}
			msg.Content = append(msg.Content, llm.ContentBlock{Type: llm.BlockToolUse, ID: item.CallID, Name: item.Name, Input: json.RawMessage(item.Arguments)})
		case "custom_tool_call", "tool_search_call":
			return llm.Message{}, stop, usage, flashError("unsupported_tool", "Responses 返回了本 agent 未声明的工具类型")
		}
	}
	if r.Status == "completed" && len(msg.ToolUses()) > 0 {
		stop = "tool_use"
	}
	if err := validateFlashResponse(msg, stop); err != nil {
		return llm.Message{}, stop, usage, err
	}
	return msg, stop, usage, nil
}

func (p *flashResponsesProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	data, req, err := p.request(ctx, req, false)
	if err != nil {
		return llm.Message{}, "", llm.Usage{}, err
	}
	resp, err := p.do(ctx, data, false)
	if err != nil {
		return llm.Message{}, "", llm.Usage{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, flashResponsesLimit+1))
	if err != nil {
		return llm.Message{}, "", llm.Usage{}, err
	}
	if len(raw) > flashResponsesLimit {
		return llm.Message{}, "", llm.Usage{}, flashError("oversize_response", "Responses 超过本地32MiB限制")
	}
	msg, stop, usage, err := decodeFlashResponse(raw)
	if err == nil {
		err = p.integrity.validateResponse(req, msg, stop)
	}
	if err != nil {
		return llm.Message{}, stop, usage, err
	}
	p.integrity.remember(ctx, msg)
	return msg, stop, usage, nil
}

type flashResponsesFrame struct {
	Type      string          `json:"type"`
	Index     *int            `json:"output_index"`
	ItemID    string          `json:"item_id"`
	Delta     string          `json:"delta"`
	Arguments string          `json:"arguments"`
	Item      json.RawMessage `json:"item"`
	Response  json.RawMessage `json:"response"`
	Error     json.RawMessage `json:"error"`
}

type flashResponseToolState struct {
	item      flashResponseItem
	arguments strings.Builder
	done      bool
}

type flashResponseStream struct {
	tools    map[int]*flashResponseToolState
	ids      map[string]int
	bytes    int
	thinking strings.Builder
}

func (s *flashResponseStream) checkSize(n int) error {
	s.bytes += n
	if s.bytes > flashResponsesLimit {
		return flashError("oversize_response", "Responses 流超过本地32MiB限制")
	}
	return nil
}

func (s *flashResponseStream) toolFor(f flashResponsesFrame) (*flashResponseToolState, error) {
	if f.Index == nil || *f.Index < 0 || *f.Index > 4096 {
		return nil, flashError("invalid_tool_index", "Responses 工具事件缺少有效 output_index")
	}
	t := s.tools[*f.Index]
	if t == nil || f.ItemID == "" || f.ItemID != t.item.ID {
		return nil, flashError("invalid_tool_identity", "Responses 工具事件的 item_id/output_index 不匹配")
	}
	return t, nil
}

func (s *flashResponseStream) observe(f flashResponsesFrame) error {
	switch f.Type {
	case "response.output_item.added":
		var item flashResponseItem
		if json.Unmarshal(f.Item, &item) != nil {
			return flashError("invalid_item", "Responses item 不能解析")
		}
		if item.Type != "function_call" {
			return nil
		}
		if f.Index == nil || *f.Index < 0 || *f.Index > 4096 || item.ID == "" || item.CallID == "" || item.Name == "" {
			return flashError("incomplete_tool", "Responses 工具 item 缺少标识")
		}
		if _, ok := s.ids[item.ID]; ok {
			return flashError("duplicate_tool_id", "Responses item id 重复")
		}
		if s.tools[*f.Index] != nil {
			return flashError("invalid_tool_index", "Responses output_index 重复")
		}
		t := &flashResponseToolState{item: item}
		t.arguments.WriteString(item.Arguments)
		s.tools[*f.Index] = t
		s.ids[item.ID] = *f.Index
		return s.checkSize(len(item.Arguments))
	case "response.function_call_arguments.delta":
		t, err := s.toolFor(f)
		if err != nil {
			return err
		}
		if t.done {
			return flashError("late_tool_delta", "已完成工具又收到参数片段")
		}
		t.arguments.WriteString(f.Delta)
		return s.checkSize(len(f.Delta))
	case "response.function_call_arguments.done":
		t, err := s.toolFor(f)
		if err != nil {
			return err
		}
		if t.arguments.Len() > 0 && t.arguments.String() != f.Arguments {
			return flashError("changed_tool_arguments", "Responses 完整参数与流片段不一致")
		}
		t.arguments.Reset()
		t.arguments.WriteString(f.Arguments)
		t.done = true
		return validateFlashTool(llm.ContentBlock{ID: t.item.CallID, Name: t.item.Name, Input: json.RawMessage(f.Arguments)})
	case "response.output_item.done":
		var item flashResponseItem
		if json.Unmarshal(f.Item, &item) != nil {
			return flashError("invalid_item", "Responses 完成 item 不能解析")
		}
		if item.Type != "function_call" {
			return nil
		}
		f.ItemID = item.ID
		t, err := s.toolFor(f)
		if err != nil {
			return err
		}
		if item.CallID != t.item.CallID || item.Name != t.item.Name || (t.arguments.Len() > 0 && item.Arguments != t.arguments.String()) {
			return flashError("changed_tool_arguments", "Responses 完成工具与已收集片段不一致")
		}
		t.arguments.Reset()
		t.arguments.WriteString(item.Arguments)
		t.done = true
		return validateFlashTool(llm.ContentBlock{ID: item.CallID, Name: item.Name, Input: json.RawMessage(item.Arguments)})
	}
	return nil
}

func (s *flashResponseStream) validateFinal(raw []byte) error {
	var response flashResponseEnvelope
	if json.Unmarshal(raw, &response) != nil {
		return flashError("invalid_response", "Responses 终态无效")
	}
	seen := map[int]bool{}
	for i, rawItem := range response.Output {
		var item flashResponseItem
		if json.Unmarshal(rawItem, &item) != nil {
			return flashError("invalid_item", "Responses 终态item无效")
		}
		if item.Type != "function_call" {
			continue
		}
		prior := s.tools[i]
		if prior == nil {
			return flashError("missing_tool_item", "Responses 完成结果含未开始的工具")
		}
		if prior.item.ID != item.ID || prior.item.CallID != item.CallID || prior.item.Name != item.Name || (prior.arguments.Len() > 0 && prior.arguments.String() != item.Arguments) {
			return flashError("changed_tool_arguments", "Responses 终态工具与流中工具不一致")
		}
		seen[i] = true
	}
	if len(seen) != len(s.tools) {
		return flashError("missing_tool_item", "Responses 终态丢失已开始的工具")
	}
	return nil
}

func (p *flashResponsesProvider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		data, req, err := p.request(ctx, req, true)
		if err != nil {
			yield(llm.StreamEvent{}, err)
			return
		}
		resp, err := p.do(ctx, data, true)
		if err != nil {
			yield(llm.StreamEvent{}, err)
			return
		}
		defer resp.Body.Close()
		state := &flashResponseStream{tools: map[int]*flashResponseToolState{}, ids: map[string]int{}}
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 64*1024), flashResponsesLimit)
		if !yield(llm.StreamEvent{Type: llm.SEMessageStart}, nil) {
			return
		}
		for {
			event, payload, err := readFlashResponsesFrame(scanner)
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = flashError("incomplete_stream", "Responses 未收到终态事件；工具未执行")
				}
				yield(llm.StreamEvent{}, err)
				return
			}
			var frame flashResponsesFrame
			if json.Unmarshal([]byte(payload), &frame) != nil {
				yield(llm.StreamEvent{}, flashError("invalid_frame", "Responses SSE JSON 无效"))
				return
			}
			if event != "" {
				if frame.Type != "" && frame.Type != event {
					yield(llm.StreamEvent{}, flashError("invalid_frame", "Responses SSE event 与type冲突"))
					return
				}
				frame.Type = event
			}
			if err := state.observe(frame); err != nil {
				yield(llm.StreamEvent{}, err)
				return
			}
			switch frame.Type {
			case "response.reasoning_text.delta":
				if err := state.checkSize(len(frame.Delta)); err != nil {
					yield(llm.StreamEvent{}, err)
					return
				}
				state.thinking.WriteString(frame.Delta)
				if frame.Delta != "" && !yield(llm.StreamEvent{Type: llm.SEThinkingDelta, Text: frame.Delta}, nil) {
					return
				}
			case "response.failed", "error":
				if len(frame.Error) == 0 || string(frame.Error) == "null" {
					var e flashResponseEnvelope
					_ = json.Unmarshal(frame.Response, &e)
					frame.Error = e.Error
				}
				if len(frame.Error) == 0 || string(frame.Error) == "null" {
					frame.Error = json.RawMessage(payload)
				}
				yield(llm.StreamEvent{}, flashRemoteError(frame.Error))
				return
			case "response.completed", "response.incomplete":
				var final flashResponseEnvelope
				if json.Unmarshal(frame.Response, &final) != nil || (frame.Type == "response.completed" && final.Status != "completed") || (frame.Type == "response.incomplete" && final.Status != "incomplete") {
					yield(llm.StreamEvent{}, flashError("invalid_response", "Responses 终态事件与状态不一致"))
					return
				}
				msg, stop, usage, err := decodeFlashResponse(frame.Response)
				if err == nil {
					err = state.validateFinal(frame.Response)
				}
				if err == nil {
					err = p.integrity.validateResponse(req, msg, stop)
				}
				if err != nil {
					yield(llm.StreamEvent{}, err)
					return
				}
				var thought strings.Builder
				var items []json.RawMessage
				for _, b := range msg.Content {
					if b.Type == llm.BlockThinking {
						thought.WriteString(b.Thinking)
						raw, e := flashReplayReasoning(b)
						if e != nil {
							yield(llm.StreamEvent{}, e)
							return
						}
						items = append(items, raw...)
					}
				}
				full := thought.String()
				if !strings.HasPrefix(full, state.thinking.String()) {
					yield(llm.StreamEvent{}, flashError("changed_reasoning", "Responses 终态思考与流片段不一致"))
					return
				}
				if tail := strings.TrimPrefix(full, state.thinking.String()); tail != "" {
					if !yield(llm.StreamEvent{Type: llm.SEThinkingDelta, Text: tail}, nil) {
						return
					}
				}
				if full != "" {
					if !yield(llm.StreamEvent{Type: llm.SEThinkingSignature, Text: flashEncodeReasoning(full, items)}, nil) {
						return
					}
				}
				p.integrity.remember(ctx, msg)
				for _, b := range msg.Content {
					switch b.Type {
					case llm.BlockText:
						if !yield(llm.StreamEvent{Type: llm.SETextDelta, Text: b.Text}, nil) {
							return
						}
					case llm.BlockToolUse:
						if !yield(llm.StreamEvent{Type: llm.SEToolUseStart, ToolID: b.ID, ToolName: b.Name}, nil) {
							return
						}
						if !yield(llm.StreamEvent{Type: llm.SEToolInputJSON, Text: string(b.Input)}, nil) {
							return
						}
					}
				}
				if !yield(llm.StreamEvent{Type: llm.SEMessageDelta, StopReason: stop, Usage: usage}, nil) {
					return
				}
				yield(llm.StreamEvent{Type: llm.SEMessageStop}, nil)
				return
			}
		}
	}
}

func readFlashResponsesFrame(scanner *bufio.Scanner) (string, string, error) {
	var event string
	var data strings.Builder
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if data.Len() > 0 {
				return event, strings.TrimSuffix(data.String(), "\n"), nil
			}
			event = ""
			continue
		}
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		}
		if strings.HasPrefix(line, "data:") {
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			data.WriteByte('\n')
			if data.Len() > flashResponsesLimit {
				return "", "", flashError("oversize_frame", "Responses SSE帧超过32MiB")
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", "", err
	}
	if data.Len() > 0 {
		return event, strings.TrimSuffix(data.String(), "\n"), nil
	}
	return "", "", io.EOF
}

var _ llm.Provider = (*flashProvider)(nil)
var _ llm.Provider = (*flashResponsesProvider)(nil)
var _ error = (*FlashProtocolError)(nil)
var _ = time.Now
