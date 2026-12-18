package gateway

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// buildFormatRequest maps one provider-neutral model call onto the configured
// wire format. Endpoints, headers and body shapes are explicit; an unknown
// format is rejected by Config.Validate before any request is sent.
func buildFormatRequest(cfg Config, system, user string, maxTokens int) ([]byte, string, map[string]string, error) {
	switch cfg.Format {
	case "anthropic":
		req := anthropicRequest{
			Model:     cfg.Model,
			System:    system,
			Messages:  []Message{{Role: "user", Content: user}},
			MaxTokens: maxTokens,
			Stream:    cfg.Stream,
		}
		if req.MaxTokens <= 0 {
			req.MaxTokens = 1024
		}
		body, err := json.Marshal(req)
		if err != nil {
			return nil, "", nil, err
		}
		headers := map[string]string{
			"x-api-key":         cfg.APIKey,
			"anthropic-version": "2023-06-01",
		}
		return body, cfg.BaseURL + "/messages", headers, nil
	case "openai-responses":
		req := responsesRequest{
			Model:           cfg.Model,
			Input:           []responsesInput{{Role: "system", Content: system}, {Role: "user", Content: user}},
			MaxOutputTokens: maxTokens,
			Stream:          cfg.Stream,
		}
		body, err := json.Marshal(req)
		if err != nil {
			return nil, "", nil, err
		}
		return body, cfg.BaseURL + "/responses", map[string]string{
			"Authorization": "Bearer " + cfg.APIKey,
		}, nil
	default:
		req := chatRequest{
			Model:          cfg.Model,
			Messages:       []Message{{Role: "system", Content: system}, {Role: "user", Content: user}},
			ResponseFormat: &responseFormat{Type: "json_object"},
			Stream:         cfg.Stream,
		}
		if cfg.Stream {
			req.StreamOptions = &streamOptions{IncludeUsage: true}
		}
		if maxTokens > 0 {
			req.MaxTokens = maxTokens
		}
		body, err := json.Marshal(req)
		if err != nil {
			return nil, "", nil, err
		}
		return body, cfg.BaseURL + "/chat/completions", map[string]string{
			"Authorization": "Bearer " + cfg.APIKey,
		}, nil
	}
}

type anthropicRequest struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	System    string    `json:"system,omitempty"`
	Messages  []Message `json:"messages"`
	Stream    bool      `json:"stream,omitempty"`
}

type anthropicUsage struct {
	InputTokens              int  `json:"input_tokens"`
	OutputTokens             int  `json:"output_tokens"`
	CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
}

func (u anthropicUsage) usage() Usage {
	read, hasRead := 0, u.CacheReadInputTokens != nil
	if u.CacheReadInputTokens != nil {
		read = *u.CacheReadInputTokens
	}
	write, hasWrite := 0, u.CacheCreationInputTokens != nil
	if u.CacheCreationInputTokens != nil {
		write = *u.CacheCreationInputTokens
	}
	prompt := u.InputTokens + read + write
	total := prompt + u.OutputTokens
	return Usage{
		PromptTokens: prompt, CompletionTokens: u.OutputTokens, TotalTokens: total,
		CacheObserved: hasRead || hasWrite, CacheReadTokens: read, CacheWriteTokens: write,
	}
}

type anthropicResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StopReason string         `json:"stop_reason"`
	Usage      anthropicUsage `json:"usage"`
}

func normalizeAnthropicFinish(reason string) string {
	switch reason {
	case "max_tokens":
		return "length"
	case "end_turn", "stop_sequence", "tool_use":
		return "stop"
	default:
		return reason
	}
}

type responsesInput struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responsesRequest struct {
	Model           string           `json:"model"`
	Input           []responsesInput `json:"input"`
	MaxOutputTokens int              `json:"max_output_tokens,omitempty"`
	Stream          bool             `json:"stream,omitempty"`
}

type responsesUsage struct {
	InputTokens        int `json:"input_tokens"`
	OutputTokens       int `json:"output_tokens"`
	TotalTokens        int `json:"total_tokens"`
	InputTokensDetails *struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputTokensDetails *struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

func (u responsesUsage) usage() Usage {
	total := u.TotalTokens
	if total == 0 {
		total = u.InputTokens + u.OutputTokens
	}
	result := Usage{
		PromptTokens: u.InputTokens, CompletionTokens: u.OutputTokens, TotalTokens: total,
	}
	if u.InputTokensDetails != nil && u.InputTokensDetails.CachedTokens != nil {
		result.CacheObserved = true
		result.CacheReadTokens = *u.InputTokensDetails.CachedTokens
		result.CacheHitTokens = *u.InputTokensDetails.CachedTokens
	}
	if u.OutputTokensDetails != nil && u.OutputTokensDetails.ReasoningTokens != nil {
		result.ReasoningTokens = *u.OutputTokensDetails.ReasoningTokens
	}
	return result
}

type responsesResponse struct {
	OutputText        string `json:"output_text"`
	Status            string `json:"status"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Output []struct {
		Type    string `json:"type"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
	Usage *responsesUsage `json:"usage"`
}

func (r responsesResponse) text() string {
	if r.OutputText != "" {
		return r.OutputText
	}
	var builder strings.Builder
	for _, item := range r.Output {
		for _, block := range item.Content {
			if block.Type == "output_text" || block.Type == "text" {
				builder.WriteString(block.Text)
			}
		}
	}
	return builder.String()
}

func (r responsesResponse) finishReason() string {
	if r.Status == "incomplete" && r.IncompleteDetails != nil && r.IncompleteDetails.Reason == "max_output_tokens" {
		return "length"
	}
	if r.Status == "failed" {
		return "error"
	}
	return "stop"
}

func decodeFormatResponse(format string, data []byte) (string, Usage, string, error) {
	switch format {
	case "anthropic":
		var response anthropicResponse
		if err := json.Unmarshal(data, &response); err != nil {
			return "", Usage{}, "", fmt.Errorf("gateway: decode response: %w", err)
		}
		if len(response.Content) == 0 {
			return "", Usage{}, "", fmt.Errorf("gateway: empty content")
		}
		var builder strings.Builder
		for _, block := range response.Content {
			if block.Type == "text" || block.Type == "" {
				builder.WriteString(block.Text)
			}
		}
		return builder.String(), response.Usage.usage(), normalizeAnthropicFinish(response.StopReason), nil
	case "openai-responses":
		var response responsesResponse
		if err := json.Unmarshal(data, &response); err != nil {
			return "", Usage{}, "", fmt.Errorf("gateway: decode response: %w", err)
		}
		content := response.text()
		if content == "" && response.Status == "" {
			return "", Usage{}, "", fmt.Errorf("gateway: empty responses output")
		}
		usage := Usage{}
		if response.Usage != nil {
			usage = response.Usage.usage()
		}
		if response.Status == "failed" {
			return "", usage, "", fmt.Errorf("gateway: responses request failed")
		}
		return content, usage, response.finishReason(), nil
	default:
		var response chatResponse
		if err := json.Unmarshal(data, &response); err != nil {
			return "", Usage{}, "", fmt.Errorf("gateway: decode response: %w", err)
		}
		if len(response.Choices) == 0 {
			return "", Usage{}, "", fmt.Errorf("gateway: empty choices")
		}
		return response.Choices[0].Message.Content, response.Usage, response.Choices[0].FinishReason, nil
	}
}

func (c *Client) readStreamAnthropic(body io.Reader, emit StreamFunc) (content string, usage Usage, finishReason string, err error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), int(c.cfg.MaxBodyBytes))
	var total int64
	idle := c.cfg.StreamIdleTimeout
	if idle <= 0 {
		idle = DefaultStreamIdleTimeout
	}
	last := time.Now()
	for scanner.Scan() {
		if time.Since(last) > idle {
			return content, usage, finishReason, fmt.Errorf("gateway: stream idle timeout after %s", idle)
		}
		last = time.Now()
		line := scanner.Text()
		total += int64(len(line)) + 1
		if total > c.cfg.MaxBodyBytes {
			return content, usage, finishReason, fmt.Errorf("gateway: stream response exceeds %d bytes", c.cfg.MaxBodyBytes)
		}
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var event struct {
			Type    string `json:"type"`
			Message *struct {
				Usage *anthropicUsage `json:"usage"`
			} `json:"message"`
			Delta *struct {
				Type       string `json:"type"`
				Text       string `json:"text"`
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
			Usage *anthropicUsage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return content, usage, finishReason, fmt.Errorf("gateway: decode stream event: %w", err)
		}
		switch event.Type {
		case "message_start":
			if event.Message != nil && event.Message.Usage != nil {
				usage = event.Message.Usage.usage()
			}
		case "content_block_delta":
			if event.Delta != nil && event.Delta.Text != "" {
				content += event.Delta.Text
				if emit != nil {
					emit(StreamEvent{ContentDelta: event.Delta.Text})
				}
			}
		case "message_delta":
			if event.Usage != nil {
				merged := anthropicUsage{
					InputTokens:  usage.PromptTokens,
					OutputTokens: event.Usage.OutputTokens,
				}
				if event.Usage.CacheReadInputTokens != nil {
					merged.CacheReadInputTokens = event.Usage.CacheReadInputTokens
				}
				if event.Usage.CacheCreationInputTokens != nil {
					merged.CacheCreationInputTokens = event.Usage.CacheCreationInputTokens
				}
				usage = merged.usage()
				if emit != nil {
					current := usage
					emit(StreamEvent{Usage: &current})
				}
			}
			if event.Delta != nil && event.Delta.StopReason != "" {
				finishReason = normalizeAnthropicFinish(event.Delta.StopReason)
			}
		case "message_stop":
			if finishReason == "" {
				finishReason = "stop"
			}
			if emit != nil {
				emit(StreamEvent{FinishReason: finishReason})
			}
			return content, usage, finishReason, nil
		case "error":
			return content, usage, finishReason, fmt.Errorf("gateway: provider stream error")
		}
	}
	if err := scanner.Err(); err != nil {
		return content, usage, finishReason, fmt.Errorf("gateway: read stream: %w", err)
	}
	if finishReason == "" {
		finishReason = "stop"
	}
	return content, usage, finishReason, nil
}

func (c *Client) readStreamResponses(body io.Reader, emit StreamFunc) (content string, usage Usage, finishReason string, err error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), int(c.cfg.MaxBodyBytes))
	var total int64
	idle := c.cfg.StreamIdleTimeout
	if idle <= 0 {
		idle = DefaultStreamIdleTimeout
	}
	last := time.Now()
	for scanner.Scan() {
		if time.Since(last) > idle {
			return content, usage, finishReason, fmt.Errorf("gateway: stream idle timeout after %s", idle)
		}
		last = time.Now()
		line := scanner.Text()
		total += int64(len(line)) + 1
		if total > c.cfg.MaxBodyBytes {
			return content, usage, finishReason, fmt.Errorf("gateway: stream response exceeds %d bytes", c.cfg.MaxBodyBytes)
		}
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var event struct {
			Type     string             `json:"type"`
			Delta    string             `json:"delta"`
			Response *responsesResponse `json:"response"`
			Error    *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return content, usage, finishReason, fmt.Errorf("gateway: decode stream event: %w", err)
		}
		switch event.Type {
		case "response.output_text.delta":
			if event.Delta != "" {
				content += event.Delta
				if emit != nil {
					emit(StreamEvent{ContentDelta: event.Delta})
				}
			}
		case "response.completed", "response.incomplete":
			if event.Response != nil {
				if content == "" {
					content = event.Response.text()
				}
				if event.Response.Usage != nil {
					usage = event.Response.Usage.usage()
				}
				finishReason = event.Response.finishReason()
				if event.Type == "response.incomplete" && finishReason == "stop" {
					finishReason = "length"
				}
				if emit != nil {
					current := usage
					emit(StreamEvent{Usage: &current, FinishReason: finishReason})
				}
				return content, usage, finishReason, nil
			}
		case "response.failed", "error":
			return content, usage, finishReason, fmt.Errorf("gateway: provider stream error")
		}
	}
	if err := scanner.Err(); err != nil {
		return content, usage, finishReason, fmt.Errorf("gateway: read stream: %w", err)
	}
	if finishReason == "" {
		finishReason = "stop"
	}
	return content, usage, finishReason, nil
}
