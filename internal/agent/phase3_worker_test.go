package agent

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPhase3WorkerToolsViaToolBroker exercises the real one-shot worker (shim +
// RLIMIT + Python handler) through ToolBroker: read-only analysis, python_script
// timeout consistency, curl response body, and workspace write confinement.
// It skips when the cobble binary (__shim host) has not been built.
func TestPhase3WorkerToolsViaToolBroker(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, "bin", "cobble")); err != nil || info.IsDir() {
		t.Skip("bin/cobble not built; run ./start.sh build before this integration test")
	}
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	solver, err := e.CreateSessionWithRole("worker solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(e.sessionDir(solver.ID), "workspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "sample.txt"), []byte("hello cobble worker\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// file (read-only, allowed for solver without approval).
	out := p3Execute(t, e, solver.ID, "file", `{"path":"workspace/sample.txt"}`)
	if out.IsError || (!strings.Contains(out.Output, "ASCII text") && !strings.Contains(out.Output, "summary:")) {
		t.Fatalf("worker file tool: %+v", out)
	}
	if extractEvidenceID(out.Output) == "" {
		t.Fatalf("worker tool output should carry t evidence: %s", out.Output)
	}

	// Default policy asks for python_script; a rule allows it for this test.
	addAllowRule(t, e, "allow-worker-scripts", "python_script", "", 100)
	out = p3Execute(t, e, solver.ID, "python_script", `{"code":"print('py-ok', 1+1)"}`)
	if out.IsError || !strings.Contains(out.Output, "py-ok 2") {
		t.Fatalf("python_script: %+v", out)
	}
	// python_script timeout follows the manifest/override (not a hardcoded 20s).
	out = p3Execute(t, e, solver.ID, "python_script", `{"code":"import time\ntime.sleep(3)\nprint('late')","timeout_s":1}`)
	if !out.IsError || !strings.Contains(out.Output, "timed_out: true") && !strings.Contains(out.Output, "timed_out: True") {
		t.Fatalf("python_script timeout: %+v", out)
	}
	if strings.Contains(out.Output, "late\n") && !strings.Contains(out.Output, "timed_out: true") {
		t.Fatalf("python_script timeout did not stop the script: %+v", out)
	}

	// curl returns headers + body (no /dev/null discard) through the governed proxy.
	addAllowRule(t, e, "allow-worker-curl", "curl", "", 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Trace", "trace-1")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("curl-body-marker"))
	}))
	defer server.Close()
	out = p3Execute(t, e, solver.ID, "curl", mustJSON(map[string]any{"url": server.URL + "/x", "method": "GET"}))
	if out.IsError || !strings.Contains(out.Output, "curl-body-marker") || !strings.Contains(out.Output, "200") {
		t.Fatalf("worker curl body: %+v", out)
	}

	// Archive extraction destination outside workspace is refused by the worker.
	addAllowRule(t, e, "allow-worker-unzip", "unzip", "", 100)
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("inside.txt")
	_, _ = w.Write([]byte("inside"))
	_ = zw.Close()
	if err := os.WriteFile(filepath.Join(ws, "a.zip"), zbuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	out = p3Execute(t, e, solver.ID, "unzip", `{"archive":"workspace/a.zip","action":"extract","dest":"uploads/evil"}`)
	if !out.IsError || !strings.Contains(out.Output, "escapes workspace") {
		t.Fatalf("worker write escape not rejected: %+v", out)
	}
	// Default destination stays inside the workspace.
	out = p3Execute(t, e, solver.ID, "unzip", `{"archive":"workspace/a.zip","action":"extract"}`)
	if out.IsError {
		t.Fatalf("worker unzip default dest: %+v", out)
	}
	if _, err := os.Stat(filepath.Join(ws, "data", "extracted", "a", "inside.txt")); err != nil {
		t.Fatalf("extracted file missing under workspace: %v", err)
	}
}

// TestPhase3WorkerToolVisibilityAndPolicy is the deterministic policy half that
// does not need the worker binary.
func TestPhase3WorkerToolVisibilityAndPolicy(t *testing.T) {
	e := phase3Engine(t, nil)
	solver, err := e.CreateSessionWithRole("worker policy", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	triage, _ := e.CreateSessionWithRole("worker triage", "fake", "triage")
	solverTools := BuildTools(e.broker, solver.ID, "r", "t", "l", "solver")
	triageTools := BuildTools(e.broker, triage.ID, "r", "t", "l", "triage")
	if !hasTool(solverTools, "ghidra") || !hasTool(solverTools, "seven_zip") || !hasTool(solverTools, "log_analysis") {
		t.Fatal("worker manifest tools missing from solver toolset")
	}
	if hasTool(triageTools, "ghidra") || hasTool(triageTools, "unzip") || !hasTool(triageTools, "readelf") {
		t.Fatal("worker tool visibility for triage is wrong")
	}
	cases := []struct {
		tool    string
		input   string
		approve bool
	}{
		{"file", `{"path":"workspace/x"}`, false},
		{"readelf", `{"path":"workspace/x","mode":"headers"}`, false},
		{"unzip", `{"archive":"workspace/a.zip","action":"list"}`, false},
		{"unzip", `{"archive":"workspace/a.zip","action":"extract"}`, true},
		{"binwalk", `{"path":"workspace/x","mode":"scan"}`, false},
		{"binwalk", `{"path":"workspace/x","mode":"extract"}`, true},
		{"tshark", `{"path":"workspace/x.pcap","mode":"fields","fields":["frame.number"]}`, false},
		{"tshark", `{"path":"workspace/x.pcap","mode":"objects"}`, true},
		{"python_script", `{"code":"print(1)"}`, true},
		{"ghidra", `{"path":"workspace/x","functions":[]}`, true},
		{"curl", `{"url":"https://example.test/","method":"GET"}`, true},
		{"upx", `{"path":"workspace/x","action":"test"}`, false},
		{"upx", `{"path":"workspace/x","action":"unpack"}`, true},
	}
	for _, c := range cases {
		dec := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: c.tool, Input: []byte(c.input)}, solver)
		if dec.Approval != c.approve || dec.Deny != "" {
			t.Fatalf("policy %s %s: %+v (want approval=%v)", c.tool, c.input, dec, c.approve)
		}
	}
	// Control/discovery tools never count as success evidence or create t rows.
	if !researchOrDelegationTool("Skill") || !researchOrDelegationTool("tool_search") || !researchOrDelegationTool("mcp_discover") {
		t.Fatal("control tools not classified as non-evidence")
	}
	if researchOrDelegationTool("traffic_search") || researchOrDelegationTool("custom__x") || researchOrDelegationTool("web_search") || researchOrDelegationTool("file") {
		t.Fatal("environment tools must count as evidence")
	}
	if researchEvidenceKind("traffic_search") != "traffic" || researchEvidenceKind("browser") != "browser" ||
		researchEvidenceKind("mcp__s__t") != "mcp" || researchEvidenceKind("custom__x") != "custom" ||
		researchEvidenceKind("shell_send") != "pty" || researchEvidenceKind("file") != "worker" {
		t.Fatal("evidence kinds mismatch")
	}
}
