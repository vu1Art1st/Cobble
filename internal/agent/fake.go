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

type fakePlanStep struct {
	ToolCall *struct {
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"tool_call"`
	Text string `json:"text"`
}

type fakePlan struct {
	Steps []fakePlanStep `json:"steps"`
}

func parseFakePlan(text string) (fakePlan, bool) {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "FAKE_PLAN:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "FAKE_PLAN:"))
		var plan fakePlan
		if err := json.Unmarshal([]byte(payload), &plan); err == nil && len(plan.Steps) > 0 {
			return plan, true
		}
	}
	return fakePlan{}, false
}

// allMessageText flattens text and tool-result text of the conversation for
// deterministic placeholder substitution in scripted fake plans.
func allMessageText(req llm.CompletionRequest) string {
	var sb strings.Builder
	for _, m := range req.Messages {
		for _, b := range m.Content {
			switch b.Type {
			case llm.BlockText:
				sb.WriteString(b.Text)
				sb.WriteString("\n")
			case llm.BlockToolResult:
				for _, c := range b.Content {
					if c.Type == llm.BlockText {
						sb.WriteString(c.Text)
						sb.WriteString("\n")
					}
				}
			}
		}
	}
	return sb.String()
}

func evidenceIDsInOrder(text string) []string {
	var out []string
	for i := 0; i < len(text); i++ {
		idx := strings.Index(text[i:], "evidence_id=")
		if idx < 0 {
			break
		}
		start := i + idx + len("evidence_id=")
		rest := text[start:]
		id := ""
		for _, r := range rest {
			if (r >= '0' && r <= '9') || (len(id) == 0 && r == 't') {
				id += string(r)
				continue
			}
			break
		}
		if len(id) > 1 {
			out = append(out, id)
		}
		i = start + len(id) - 1
	}
	return out
}

func lastEvidenceID(text string) string {
	ids := evidenceIDsInOrder(text)
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

func previousEvidenceID(text string) string {
	ids := evidenceIDsInOrder(text)
	for i := len(ids) - 2; i >= 0; i-- {
		if ids[i] != ids[len(ids)-1] {
			return ids[i]
		}
	}
	return ""
}

func lastChildSessionID(text string) string {
	needle := `"session_id":"s-`
	idx := strings.LastIndex(text, needle)
	if idx < 0 {
		needle = `"session_id": "s-`
		idx = strings.LastIndex(text, needle)
	}
	if idx < 0 {
		return ""
	}
	rest := text[idx+len(`"session_id":`):]
	rest = strings.TrimSpace(rest)
	rest = strings.TrimLeft(rest, `"`)
	end := 0
	for end < len(rest) {
		c := rest[end]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			end++
			continue
		}
		break
	}
	return rest[:end]
}

func substituteFakePlaceholders(raw json.RawMessage, history string) json.RawMessage {
	text := string(raw)
	if strings.Contains(text, "__LAST_EVIDENCE_ID__") {
		if id := lastEvidenceID(history); id != "" {
			text = strings.ReplaceAll(text, "__LAST_EVIDENCE_ID__", id)
		}
	}
	if strings.Contains(text, "__PREVIOUS_EVIDENCE_ID__") {
		if id := previousEvidenceID(history); id != "" {
			text = strings.ReplaceAll(text, "__PREVIOUS_EVIDENCE_ID__", id)
		}
	}
	if strings.Contains(text, "__LAST_CHILD_SESSION_ID__") {
		if id := lastChildSessionID(history); id != "" {
			text = strings.ReplaceAll(text, "__LAST_CHILD_SESSION_ID__", id)
		}
	}
	if json.Valid([]byte(text)) {
		return json.RawMessage(text)
	}
	return raw
}

func (p *fakeProvider) respond(req llm.CompletionRequest) (llm.Message, string, llm.Usage) {
	usage := llm.Usage{InputTokens: 640, OutputTokens: 96}
	userText := lastUserText(req)
	// Host research continuation prompts must not trigger tool calls: a scripted
	// model that simply ignores the continuation ends as stalled after 3 checks.
	if strings.HasPrefix(strings.TrimSpace(userText), "目标尚未通过完成检查") {
		return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Thinking: "收到续研检查点，但计划已结束。"},
			llm.TextBlock("阶段检查点：当前计划已结束，没有新的工具动作。"),
		}}, "end_turn", usage
	}
	allText := allMessageText(req)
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
	// Scripted multi-step plans: find the latest user message carrying FAKE_PLAN
	// and derive the step from the number of assistant messages after it.
	planIdx := -1
	var plan fakePlan
	for i := len(req.Messages) - 1; i >= 0; i-- {
		m := req.Messages[i]
		if m.Role != llm.RoleUser {
			continue
		}
		if p, ok := parseFakePlan(m.Text()); ok {
			planIdx = i
			plan = p
			break
		}
	}
	if planIdx >= 0 {
		// Only follow the plan while the current request is still inside the same
		// task (tool result or the plan message itself), not a later plain hint.
		last := req.Messages[len(req.Messages)-1]
		insidePlan := lastMessageIsToolResult(req) || last.Role == llm.RoleUser
		if insidePlan {
			step := 0
			for i := planIdx + 1; i < len(req.Messages); i++ {
				if req.Messages[i].Role == llm.RoleAssistant {
					step++
				}
			}
			if step >= len(plan.Steps) {
				return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
					llm.TextBlock("计划已完成（伪模型）。"),
				}}, "end_turn", usage
			}
			cur := plan.Steps[step]
			if cur.ToolCall != nil && cur.ToolCall.Name != "" {
				input := cur.ToolCall.Input
				if len(input) == 0 {
					input = json.RawMessage("{}")
				}
				input = substituteFakePlaceholders(input, allText)
				content := []llm.ContentBlock{
					{Type: llm.BlockThinking, Thinking: "按脚本执行工具调用。"},
					{Type: llm.BlockToolUse, ID: fmt.Sprintf("fake-plan-%d-%d", len(req.Messages)+1, step+1), Name: cur.ToolCall.Name, Input: input},
				}
				return llm.Message{Role: llm.RoleAssistant, Content: content}, "tool_use", usage
			}
			text := cur.Text
			if text == "" {
				text = "阶段总结（伪模型）。"
			}
			return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
				{Type: llm.BlockThinking, Thinking: "按脚本输出阶段总结。"},
				llm.TextBlock(text),
			}}, "end_turn", usage
		}
	}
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
