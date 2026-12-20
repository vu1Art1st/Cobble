package agent

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

func TestPhase5ProxyStreamsSSEWhileRecording(t *testing.T) {
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled = true
	traffic.Listen = "127.0.0.1:0"
	traffic.MaxBodyBytes = 1 << 20
	applySetting(t, e, "traffic", traffic)
	sess, err := e.CreateSessionWithRole("sse proxy", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/events" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: first\n\n")
		flusher.Flush()
		time.Sleep(400 * time.Millisecond)
		_, _ = io.WriteString(w, "data: second\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()
	proxyURL, caPath, ok := e.eco.proxyEndpoint(sess.ID)
	if !ok {
		t.Fatalf("proxy unavailable")
	}
	client := proxyHTTPClient(t, proxyURL, caPath)
	start := time.Now()
	resp, err := client.Get(upstream.URL + "/events")
	if err != nil {
		t.Fatalf("sse through proxy: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("sse response: status=%d type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(resp.Body)
	var lines []string
	var firstAt time.Duration
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			if firstAt == 0 {
				firstAt = time.Since(start)
			}
			lines = append(lines, line)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	total := time.Since(start)
	if len(lines) != 2 || lines[0] != "data: first" || lines[1] != "data: second" {
		t.Fatalf("streamed lines: %v", lines)
	}
	if firstAt >= 350*time.Millisecond {
		t.Fatalf("first SSE chunk was buffered: firstAt=%v total=%v", firstAt, total)
	}
	if total < 380*time.Millisecond {
		t.Fatalf("test did not wait for the delayed chunk: total=%v", total)
	}
	// The recording is written after the stream completes and preserves the
	// response body/status despite streaming without buffering the whole body.
	waitFor(t, 3*time.Second, "traffic record", func() bool {
		entries, _, _ := e.board.SearchAgentTraffic(agentTrafficFilterForTest(sess.ID))
		return len(entries) > 0
	})
	entries, _, err := e.board.SearchAgentTraffic(agentTrafficFilterForTest(sess.ID))
	if err != nil || len(entries) != 1 {
		t.Fatalf("traffic entries: %+v err=%v", entries, err)
	}
	entry := entries[0]
	expectedHost := strings.TrimPrefix(upstream.URL, "http://")
	if i := strings.LastIndex(expectedHost, ":"); i >= 0 {
		expectedHost = expectedHost[:i]
	}
	if entry.Status != 200 || entry.Host != expectedHost || entry.RespBytes != int64(len("data: first\n\ndata: second\n\n")) {
		t.Fatalf("traffic entry metadata: %+v", entry)
	}
	full, ok, err := e.board.GetAgentTraffic(entry.ID)
	if err != nil || !ok || !strings.Contains(full.RespBodyText, "data: first") || !strings.Contains(full.RespBodyText, "data: second") {
		t.Fatalf("recorded SSE body: %+v ok=%v err=%v", full, ok, err)
	}
}

func agentTrafficFilterForTest(sessionID string) blackboard.AgentTrafficFilter {
	return blackboard.AgentTrafficFilter{SessionID: sessionID, RootSessionID: sessionID, Scope: "session", Limit: 10}
}
