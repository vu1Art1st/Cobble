package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"strings"

	"github.com/Autumn-27/norma/llm"
)

// fakeProvider is a deterministic in-process provider used by automated tests
// (no network, no real model). It exercises the exact same norma loop, tool
// broker, approval and evidence path as a real provider.
type fakeProvider struct{}

func newFakeProvider() llm.Provider { return &fakeProvider{} }

func lastMessageIsToolResult(req llm.CompletionRequest) bool {
	if len(req.Messages) == 0 {
		return false
	}
	last := req.Messages[len(req.Messages)-1]
	if last.Role != llm.RoleUser {
		return false
	}
	for _, b := range last.Content {
		if b.Type == llm.BlockToolResult {
			return true
		}
	}
	return false
}

func lastUserText(req llm.CompletionRequest) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		m := req.Messages[i]
		if m.Role == llm.RoleUser && !lastMessageIsToolResult(llm.CompletionRequest{Messages: []llm.Message{m}}) {
			return m.Text()
		}
	}
	return ""
}

type fakeDirective struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

func fakeDirectives(text string) []fakeDirective {
	var out []fakeDirective
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "TOOL_CALL:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "TOOL_CALL:"))
		var item struct {
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal([]byte(payload), &item); err != nil || item.Name == "" {
			continue
		}
		if len(item.Input) == 0 {
			item.Input = json.RawMessage("{}")
		}
		out = append(out, fakeDirective{Name: item.Name, Input: item.Input})
	}
	return out
}

func (p *fakeProvider) respond(req llm.CompletionRequest) (llm.Message, string, llm.Usage) {
	usage := llm.Usage{InputTokens: 640, OutputTokens: 96}
	userText := lastUserText(req)
	if lastMessageIsToolResult(req) {
		var results []string
		if len(req.Messages) > 0 {
			for _, b := range req.Messages[len(req.Messages)-1].Content {
				if b.Type == llm.BlockToolResult {
					var txt string
					for _, c := range b.Content {
						if c.Type == llm.BlockText {
							txt += c.Text
						}
					}
					if len(txt) > 240 {
						txt = txt[:240] + "…"
					}
					results = append(results, txt)
				}
			}
		}
		text := "已完成阶段 1 伪模型演练：受治理工具均已执行并记录为工具运行、证据与审计。"
		if len(results) > 0 {
			text += "\n\n工具结果摘要：\n" + strings.Join(results, "\n---\n")
		}
		return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Thinking: "工具结果已回注，整理最终答复。"},
			llm.TextBlock(text),
		}}, "end_turn", usage
	}
	if strings.Contains(strings.ToUpper(userText), "NO_TOOLS") {
		return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			llm.TextBlock("已收到消息（伪模型仅文字回复）。"),
		}}, "end_turn", usage
	}
	if strings.Contains(userText, "预算即将用尽") {
		return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			llm.TextBlock("预算收尾：已整理当前工具结果与关键证据。"),
		}}, "end_turn", usage
	}
	directives := fakeDirectives(userText)
	content := []llm.ContentBlock{
		{Type: llm.BlockThinking, Thinking: "正在分析题目并规划受治理工具调用。"},
	}
	if len(directives) == 0 {
		directives = []fakeDirective{
			{Name: "Write", Input: json.RawMessage(`{"file_path":"workspace/fake_notes.txt","content":"phase 1 fake provider note\n"}`)},
			{Name: "Shell", Input: json.RawMessage(`{"command":"cat fake_notes.txt && echo fake-shell-ok"}`)},
		}
	}
	for i, d := range directives {
		content = append(content, llm.ContentBlock{
			Type: llm.BlockToolUse, ID: fmt.Sprintf("fake-call-%d-%d", len(req.Messages)+1, i+1), Name: d.Name, Input: d.Input,
		})
	}
	return llm.Message{Role: llm.RoleAssistant, Content: content}, "tool_use", usage
}

func (p *fakeProvider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		select {
		case <-ctx.Done():
			yield(llm.StreamEvent{}, ctx.Err())
			return
		default:
		}
		msg, stop, usage := p.respond(req)
		for _, block := range msg.Content {
			switch block.Type {
			case llm.BlockThinking:
				if !yield(llm.StreamEvent{Type: llm.SEThinkingDelta, Text: block.Thinking}, nil) {
					return
				}
			case llm.BlockText:
				if !yield(llm.StreamEvent{Type: llm.SETextDelta, Text: block.Text}, nil) {
					return
				}
			case llm.BlockToolUse:
				if !yield(llm.StreamEvent{Type: llm.SEToolUseStart, ToolID: block.ID, ToolName: block.Name}, nil) {
					return
				}
				if !yield(llm.StreamEvent{Type: llm.SEToolInputJSON, Text: string(block.Input)}, nil) {
					return
				}
			}
		}
		if !yield(llm.StreamEvent{Type: llm.SEMessageDelta, StopReason: stop, Usage: usage}, nil) {
			return
		}
		yield(llm.StreamEvent{Type: llm.SEMessageStop}, nil)
	}
}

func (p *fakeProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	select {
	case <-ctx.Done():
		return llm.Message{}, "", llm.Usage{}, ctx.Err()
	default:
	}
	msg, stop, usage := p.respond(req)
	return msg, stop, usage, nil
}
