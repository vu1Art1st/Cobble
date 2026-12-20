package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

func compactionSSEText(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	frames := []map[string]any{
		{"choices": []map[string]any{{"delta": map[string]any{"content": text}}}},
		{"choices": []map[string]any{{"delta": map[string]any{}, "finish_reason": "stop"}}},
	}
	for _, frame := range frames {
		data, _ := json.Marshal(frame)
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func compactionSSETool(w http.ResponseWriter, id, name string, args map[string]any) {
	w.Header().Set("Content-Type", "text/event-stream")
	rawArgs, _ := json.Marshal(args)
	frames := []map[string]any{
		{"choices": []map[string]any{{"delta": map[string]any{"tool_calls": []map[string]any{{
			"index": 0, "id": id, "type": "function",
			"function": map[string]any{"name": name, "arguments": string(rawArgs)},
		}}}}}},
		{"choices": []map[string]any{{"delta": map[string]any{}, "finish_reason": "tool_calls"}}},
	}
	for _, frame := range frames {
		data, _ := json.Marshal(frame)
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func TestPhase5CompactionKeepsResearchContextAndStablePrefix(t *testing.T) {
	p5SetModelKey(t)
	e, _ := phase3EngineWithSecrets(t, func(c *Config) {
		c.ContextTokens = 5000
		c.MaxTokens = 256
		c.MaxTurns = 60
	})
	var mu sync.Mutex
	mainCalls := 0
	compactionCalls := 0
	compactionSeen := false
	var postCompactionMemory, postCompactionRunState, postCompactionMarker bool
	var prefixes []string
	tIDRe := regexp.MustCompile(`evidence_id=(t\d+)`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		tools, _ := body["tools"].([]any)
		system := ""
		if msgs, ok := body["messages"].([]any); ok {
			for _, item := range msgs {
				m := item.(map[string]any)
				if m["role"] == "system" {
					system += fmt.Sprint(m["content"])
				}
			}
		}
		mu.Lock()
		if len(tools) == 0 {
			compactionCalls++
			compactionSeen = true
			mu.Unlock()
			compactionSSEText(w, "COMPACTED SUMMARY OF EARLIER TURNS")
			return
		}
		mainCalls++
		n := mainCalls
		if compactionSeen {
			if strings.Contains(system, "alpha-flag-evidence") {
				postCompactionMemory = true
				postCompactionMarker = true
			}
			if strings.Contains(system, "当前运行状态") {
				postCompactionRunState = true
			}
			prefix := system
			if idx := strings.Index(system, "\n\n研究记忆根目录："); idx >= 0 {
				prefix = system[:idx]
			}
			prefixes = append(prefixes, prefix)
		}
		lastTID := ""
		if fromHistory := tIDRe.FindAllStringSubmatch(string(data), -1); len(fromHistory) > 0 {
			lastTID = fromHistory[len(fromHistory)-1][1]
		}
		mu.Unlock()
		switch {
		case n == 1:
			compactionSSETool(w, "call-1", "research_record", map[string]any{
				"objective": "Track long-running compaction evidence",
				"entry": map[string]any{
					"kind": "hypothesis", "summary": "alpha-flag-evidence persisted in research memory",
					"scope": "compaction-test",
				},
			})
		case n >= 2 && n <= 9:
			compactionSSETool(w, fmt.Sprintf("call-%d", n), "Write", map[string]any{
				"file_path": fmt.Sprintf("workspace/noise-%d.txt", n),
				"content":   strings.Repeat(fmt.Sprintf("noise-%d ", n), 700),
			})
		case n == 10 && lastTID != "":
			compactionSSETool(w, "call-status", "research_status", map[string]any{
				"status": "completed", "summary": "compaction test completed with a recorded successful tool observation",
				"evidence_ids": []string{lastTID},
			})
		case n > 10:
			compactionSSEText(w, "FINAL ANSWER AFTER COMPACTION")
		default:
			compactionSSETool(w, fmt.Sprintf("call-extra-%d", n), "Write", map[string]any{
				"file_path": fmt.Sprintf("workspace/extra-%d.txt", n), "content": "extra",
			})
		}
	}))
	defer server.Close()
	p5AddProfile(t, e, "compact-p", server.URL+"/v1", "mock", func(p *blackboard.AgentModelProfile) {
		p.MaxRetries = 0
	})
	// profile helper alias is declared below to keep imports minimal
	sess, err := e.CreateSessionWithRole("compaction", "compact-p", "solver")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.SendMessage(sess.ID, SendMessageInput{Content: "Run the long compaction test"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 30*time.Second, "compaction run finish", func() bool {
		run, ok, _ := e.board.GetLatestAgentRun(sess.ID)
		return ok && run.EndedAt > 0
	})
	run, _, _ := e.board.GetLatestAgentRun(sess.ID)
	mu.Lock()
	defer mu.Unlock()
	if compactionCalls == 0 || !compactionSeen {
		t.Fatalf("compaction was not triggered (main=%d compaction=%d run=%+v)", mainCalls, compactionCalls, run)
	}
	if !postCompactionMemory || !postCompactionMarker {
		t.Fatalf("post-compaction request lost research memory summary (memory=%v marker=%v main=%d compaction=%d run=%+v prefixes=%d)", postCompactionMemory, postCompactionMarker, mainCalls, compactionCalls, run, len(prefixes))
	}
	if !postCompactionRunState {
		t.Fatalf("post-compaction request lost research run state")
	}
	if len(prefixes) < 2 {
		t.Fatalf("not enough post-compaction requests for prefix stability: %d", len(prefixes))
	}
	for i := 1; i < len(prefixes); i++ {
		if prefixes[i] != prefixes[0] {
			t.Fatalf("static system prefix changed after compaction/turns:\n---0---\n%s\n---%d---\n%s", prefixes[0], i, prefixes[i])
		}
	}
	// Research memory/evidence persisted and contains the marker; tool
	// observations (t IDs) remain present.
	mem, err := NewResearchMemory(e.sessionDir(sess.ID))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := mem.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	foundEntry := false
	for _, entry := range snap.Entries {
		if strings.Contains(entry.Summary, "alpha-flag-evidence") {
			foundEntry = true
		}
	}
	if !foundEntry || len(snap.Observations) == 0 {
		t.Fatalf("research memory lost entries/observations: entries=%d observations=%d", len(snap.Entries), len(snap.Observations))
	}
	if run.Status != "completed" {
		t.Fatalf("run status=%q reason=%q error=%q", run.Status, run.TerminalReason, run.Error)
	}
	// The transcript/state still exists and compaction happened without losing
	// the per-session .research directory.
	if st, err := mem.RunState(); err != nil || st == nil || st.Status != "completed" {
		t.Fatalf("run state after compaction: %+v err=%v", st, err)
	}
}
