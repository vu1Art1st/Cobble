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

	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/transcript"

	"cobble/internal/blackboard"
)

func flashTestProfile(t *testing.T, e *Engine, serverURL, format string) {
	t.Helper()
	p5AddProfile(t, e, "flash", serverURL, "deepseek-flash", func(p *blackboard.AgentModelProfile) {
		p.Format = format
		p.ContextWindow = 128000
	})
}

func flashTestTools() []llm.ToolSchema {
	return []llm.ToolSchema{{Name: "inspect", Description: "Read a fixture", InputSchema: map[string]any{"type": "object"}}}
}

func TestPhase5FlashChatInterleavedStreamAndRoundTrip(t *testing.T) {
	p5SetModelKey(t)
	e, _ := phase3EngineWithSecrets(t, nil)
	var requests atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		if requests.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			frames := []string{
				`{"choices":[{"delta":{"reasoning_content":"原始思考：先核对两个文件。"}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"inspect","arguments":"{\"path\":"}},{"index":1,"id":"b","type":"function","function":{"name":"inspect","arguments":"{\"path\":"}}]}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":"\"second.txt\"}"}},{"index":0,"function":{"arguments":"\"first.txt\"}"}}]}}]}`,
				`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
			}
			for _, frame := range frames {
				fmt.Fprintf(w, "data: %s\n\n", frame)
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		var wire []map[string]any
		_ = json.Unmarshal(body["messages"], &wire)
		found := false
		for _, m := range wire {
			if m["role"] == "assistant" && m["reasoning_content"] == "原始思考：先核对两个文件。" {
				found = true
			}
		}
		if !found {
			t.Errorf("reasoning was not replayed: %s", string(data))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"verified"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":4}}`)
	}))
	defer remote.Close()
	flashTestProfile(t, e, remote.URL+"/v1", "openai")
	provider, _, err := e.ProviderFor("flash")
	if err != nil {
		t.Fatal(err)
	}
	ctx := transcript.WithSessionID(t.Context(), "flash-roundtrip")
	req := llm.CompletionRequest{Messages: []llm.Message{llm.UserText("inspect")}, Tools: flashTestTools()}
	acc := llm.NewAccumulator()
	for ev, err := range provider.Stream(ctx, req) {
		if err != nil {
			t.Fatalf("stream: %v", err)
		}
		acc.Add(ev)
	}
	msg := acc.Message()
	calls := msg.ToolUses()
	if len(calls) != 2 || string(calls[0].Input) != `{"path":"first.txt"}` || string(calls[1].Input) != `{"path":"second.txt"}` {
		t.Fatalf("interleaved tool arguments corrupted: %+v", calls)
	}
	if acc.StopReason != "tool_use" {
		t.Fatalf("stop reason=%q", acc.StopReason)
	}
	req.Messages = append(req.Messages, msg, llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{
		llm.ToolResultText("a", "first", false), llm.ToolResultText("b", "second", false),
	}})
	reply, _, usage, err := provider.Complete(ctx, req)
	if err != nil || reply.Text() != "verified" || usage.InputTokens != 11 {
		t.Fatalf("roundtrip reply=%q usage=%+v err=%v", reply.Text(), usage, err)
	}
}

func TestPhase5FlashMalformedStreamNeverEmitsExecutableTool(t *testing.T) {
	p5SetModelKey(t)
	for name, ending := range map[string]string{
		"truncated":           `data: {"choices":[{"delta":{},"finish_reason":"length"}]}` + "\n\n",
		"bad_json":            `data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n",
		"eof":                 "",
		"done_without_finish": "data: [DONE]\n\n",
		"error_frame":         `data: {"error":{"message":"upstream interrupted"}}` + "\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := phase3EngineWithSecrets(t, nil)
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"checking\"}}]}\n\n")
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"x\",\"function\":{\"name\":\"inspect\",\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n\n")
				fmt.Fprint(w, ending)
			}))
			defer remote.Close()
			flashTestProfile(t, e, remote.URL+"/v1", "openai")
			provider, _, err := e.ProviderFor("flash")
			if err != nil {
				t.Fatal(err)
			}
			var gotErr error
			for ev, err := range provider.Stream(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("test")}, Tools: flashTestTools()}) {
				if ev.Type == llm.SEToolUseStart || ev.Type == llm.SEToolInputJSON {
					t.Fatal("incomplete tool escaped validation")
				}
				if err != nil {
					gotErr = err
				}
			}
			var protocol *FlashProtocolError
			if name == "error_frame" {
				var remoteErr *FlashRemoteError
				if !errors.As(gotErr, &remoteErr) || errors.As(gotErr, &protocol) {
					t.Fatalf("want remote error, got %v", gotErr)
				}
				return
			}
			if !errors.As(gotErr, &protocol) {
				t.Fatalf("want protocol error, got %v", gotErr)
			}
		})
	}
}

func TestPhase5FlashHistoryRepairSessionScopedAndStructuralErrors(t *testing.T) {
	p := newFlashProvider(newFakeProvider(), flashConfig{})
	ctx := transcript.WithSessionID(t.Context(), "owner")
	history := []llm.Message{
		llm.UserText("inspect fixture"),
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Thinking: "authentic reasoning"},
			{Type: llm.BlockToolUse, ID: "one", Name: "inspect", Input: json.RawMessage(`{"path":"fixture.txt"}`)},
		}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{llm.ToolResultText("one", "evidence", false)}},
	}
	p.remember(ctx, history[1])
	history[1].Content = history[1].Content[1:]
	req := llm.CompletionRequest{Messages: history, Tools: flashTestTools()}
	got, err := p.prepare(ctx, req)
	if err != nil || flashReasoning(got.Messages[1]) != "authentic reasoning" {
		t.Fatalf("restore failed: %v", err)
	}
	if flashReasoning(req.Messages[1]) != "" {
		t.Fatal("caller history mutated")
	}
	for _, sid := range []string{"other", ""} {
		other, err := p.prepare(transcript.WithSessionID(t.Context(), sid), req)
		if err != nil || flashReasoning(other.Messages[1]) != "" {
			t.Fatalf("cross-session recovery %q: %v", sid, err)
		}
	}
	unanswered := history[:2]
	orphan := []llm.Message{llm.UserText("x"), {Role: llm.RoleUser, Content: []llm.ContentBlock{llm.ToolResultText("missing", "x", false)}}}
	for name, messages := range map[string][]llm.Message{"unanswered": unanswered, "orphan": orphan} {
		_, _, _, err := p.Complete(t.Context(), llm.CompletionRequest{Messages: messages, Tools: flashTestTools()})
		var protocol *FlashProtocolError
		if !errors.As(err, &protocol) {
			t.Fatalf("%s: want structural protocol error, got %v", name, err)
		}
	}
}

func flashResponseItemJSON(id, call, name, path string) json.RawMessage {
	data, _ := json.Marshal(map[string]any{"type": "function_call", "id": id, "call_id": call, "name": name, "status": "completed", "arguments": fmt.Sprintf(`{"path":%q}`, path)})
	return data
}

func flashResponseFixture(status string, items ...json.RawMessage) []byte {
	data, _ := json.Marshal(map[string]any{
		"id": "resp_fixture", "object": "response", "status": status, "output": items,
		"usage": map[string]any{"input_tokens": 37, "output_tokens": 19, "input_tokens_details": map[string]int{"cached_tokens": 12}},
	})
	return data
}

func flashWriteEvent(w io.Writer, event string, payload any) {
	data, _ := json.Marshal(payload)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
}

func flashWriteParallel(w io.Writer, ending string, wrongIdentity bool) {
	flashWriteEvent(w, "response.created", map[string]any{"type": "response.created", "response": map[string]string{"status": "in_progress"}})
	flashWriteEvent(w, "response.reasoning_text.delta", map[string]any{"type": "response.reasoning_text.delta", "item_id": "rs_authentic", "output_index": 0, "delta": "Check both files."})
	for i := 1; i <= 2; i++ {
		flashWriteEvent(w, "response.output_item.added", map[string]any{"type": "response.output_item.added", "output_index": i, "item": map[string]string{"type": "function_call", "id": fmt.Sprint("item", i), "call_id": fmt.Sprint("call", i), "name": "inspect", "arguments": ""}})
	}
	for _, i := range []int{2, 1} {
		id := fmt.Sprint("item", i)
		if wrongIdentity {
			id = "wrong"
		}
		flashWriteEvent(w, "response.function_call_arguments.delta", map[string]any{"type": "response.function_call_arguments.delta", "output_index": i, "item_id": id, "delta": `{"path":`})
	}
	for _, i := range []int{1, 2} {
		flashWriteEvent(w, "response.function_call_arguments.delta", map[string]any{"type": "response.function_call_arguments.delta", "output_index": i, "item_id": fmt.Sprint("item", i), "delta": fmt.Sprintf(`"file%d"}`, i)})
	}
	if ending == "eof" {
		return
	}
	status := "completed"
	if ending == "incomplete" {
		status = "incomplete"
	}
	const reasoningFixture = `{"type":"reasoning","id":"rs_authentic","status":"completed","content":[{"type":"reasoning_text","text":"Check both files."}],"summary":[],"encrypted_content":"opaque-original-state"}`
	raw := flashResponseFixture(status, json.RawMessage(reasoningFixture), flashResponseItemJSON("item1", "call1", "inspect", "file1"), flashResponseItemJSON("item2", "call2", "inspect", "file2"))
	flashWriteEvent(w, "response."+status, map[string]any{"type": "response." + status, "response": json.RawMessage(raw)})
}

func TestPhase5FlashResponsesReasoningReplayAndMalformedStreams(t *testing.T) {
	p5SetModelKey(t)
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var count atomic.Int32
			e, _ := phase3EngineWithSecrets(t, nil)
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/responses" {
					t.Errorf("wrong endpoint %s", r.URL.Path)
				}
				data, _ := io.ReadAll(r.Body)
				var body map[string]json.RawMessage
				_ = json.Unmarshal(data, &body)
				if string(body["store"]) != "false" {
					t.Error("stateless contract lost")
				}
				if count.Add(1) == 1 {
					const reasoningFixture = `{"type":"reasoning","id":"rs_authentic","status":"completed","content":[{"type":"reasoning_text","text":"Check both files."}],"summary":[],"encrypted_content":"opaque-original-state"}`
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
						flashWriteParallel(w, "completed", false)
					} else {
						w.Header().Set("Content-Type", "application/json")
						_, _ = w.Write(flashResponseFixture("completed", json.RawMessage(reasoningFixture), flashResponseItemJSON("item1", "call1", "inspect", "file1"), flashResponseItemJSON("item2", "call2", "inspect", "file2")))
					}
					return
				}
				var items []json.RawMessage
				_ = json.Unmarshal(body["input"], &items)
				found := false
				for _, raw := range items {
					var item map[string]json.RawMessage
					_ = json.Unmarshal(raw, &item)
					if string(item["type"]) == `"reasoning"` {
						found = true
						if string(item["id"]) != `"rs_authentic"` || string(item["encrypted_content"]) != `"opaque-original-state"` || !strings.Contains(string(item["content"]), "Check both files.") {
							t.Errorf("reasoning item not replayed: %s", raw)
						}
					}
				}
				if !found {
					t.Error("cold resume lost reasoning item")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(flashResponseFixture("completed", json.RawMessage(`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"verified"}]}`)))
			}))
			defer remote.Close()
			flashTestProfile(t, e, remote.URL, "openai-responses")
			provider, _, err := e.ProviderFor("flash")
			if err != nil {
				t.Fatal(err)
			}
			ctx := transcript.WithSessionID(t.Context(), "responses-cold")
			req := llm.CompletionRequest{Messages: []llm.Message{llm.UserText("inspect")}, Tools: flashTestTools()}
			var msg llm.Message
			var usage llm.Usage
			if stream {
				acc := llm.NewAccumulator()
				for ev, err := range provider.Stream(ctx, req) {
					if err != nil {
						t.Fatal(err)
					}
					acc.Add(ev)
				}
				msg, usage = acc.Message(), acc.Usage
			} else {
				msg, _, usage, err = provider.Complete(ctx, req)
				if err != nil {
					t.Fatal(err)
				}
			}
			calls := msg.ToolUses()
			if len(calls) != 2 || string(calls[0].Input) != `{"path":"file1"}` || string(calls[1].Input) != `{"path":"file2"}` {
				t.Fatalf("parallel tool arguments corrupted: %+v", calls)
			}
			if usage.InputTokens != 37 || usage.OutputTokens != 19 || usage.CacheReadTokens != 12 {
				t.Fatalf("usage lost: %+v", usage)
			}
			// Cold replay: send the assistant message and tool results to a fresh
			// provider; the reasoning item must be replayed from the signature.
			provider2, _, err := e.ProviderFor("flash")
			if err != nil {
				t.Fatal(err)
			}
			req2 := llm.CompletionRequest{
				Messages: append(req.Messages, msg, llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{
					llm.ToolResultText("call1", "one", false), llm.ToolResultText("call2", "two", false),
				}}),
				Tools: flashTestTools(),
			}
			reply, _, _, err := provider2.Complete(ctx, req2)
			if err != nil || reply.Text() != "verified" {
				t.Fatalf("cold replay reply=%q err=%v", reply.Text(), err)
			}
		})
	}
	// Malformed Responses streams never execute tools.
	for _, tc := range []struct {
		name, ending string
		wrong        bool
	}{{"EOF", "eof", false}, {"truncated", "incomplete", false}, {"identity", "completed", true}} {
		t.Run("malformed_"+tc.name, func(t *testing.T) {
			e, _ := phase3EngineWithSecrets(t, nil)
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				flashWriteParallel(w, tc.ending, tc.wrong)
			}))
			defer remote.Close()
			flashTestProfile(t, e, remote.URL, "openai-responses")
			provider, _, err := e.ProviderFor("flash")
			if err != nil {
				t.Fatal(err)
			}
			var gotErr error
			for ev, err := range provider.Stream(t.Context(), llm.CompletionRequest{Messages: []llm.Message{llm.UserText("inspect")}, Tools: flashTestTools()}) {
				if ev.Type == llm.SEToolUseStart || ev.Type == llm.SEToolInputJSON {
					t.Fatal("unvalidated tools escaped")
				}
				if err != nil {
					gotErr = err
				}
			}
			var protocol *FlashProtocolError
			if !errors.As(gotErr, &protocol) {
				t.Fatalf("want protocol error, got %v", gotErr)
			}
		})
	}
}
