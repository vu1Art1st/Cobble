package agent

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/norma/llm"

	"cobble/internal/blackboard"
)

func TestPhase5ModelProfileAPICredentialsProbesAndHealth(t *testing.T) {
	e, _ := phase3EngineWithSecrets(t, nil)
	var sawAuth bool
	var lastEffort atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer super-secret-key-123" {
			sawAuth = true
		}
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[{"id":"mock-model"},{"id":"mock-model-2"}]}`)
			return
		}
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		effort, _ := body["reasoning_effort"].(string)
		lastEffort.Store(effort)
		if effort == "low" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"unsupported reasoning_effort"}}`)
			return
		}
		p5OpenAIComplete(w, "OK")
	}))
	defer server.Close()
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()

	status, created, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/model-profiles", map[string]any{
		"name": "Primary", "format": "openai", "base_url": server.URL + "/v1", "model": "mock-model",
		"api_key": "super-secret-key-123", "max_tokens": 2048, "reasoning_effort": "high",
		"thinking_type": "enabled", "is_default": true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create status=%d body=%v", status, created)
	}
	if strings.Contains(fmt.Sprint(created), "super-secret-key-123") || strings.Contains(fmt.Sprint(created), `"api_key":`) {
		t.Fatalf("create response leaked key: %v", created)
	}
	profile := created["profile"].(map[string]any)
	id := profile["id"].(string)
	if profile["is_default"] != true || profile["configured"] != true || profile["has_api_key"] != true || profile["fake"] != false {
		t.Fatalf("profile projection: %v", profile)
	}
	if ref, _ := profile["credential_ref"].(string); !strings.HasPrefix(ref, "secret:model-") {
		t.Fatalf("credential_ref=%q", ref)
	}
	// List never includes the secret and shows verified efforts only after probe.
	status, listed, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/model-profiles", nil, "")
	if status != 200 || strings.Contains(fmt.Sprint(listed), "super-secret-key-123") {
		t.Fatalf("list status=%d body=%v", status, listed)
	}
	// Test connection.
	status, tested, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/model-profiles/"+id+"/test", map[string]any{})
	if status != 200 || tested["ok"] != true || tested["reply"] != "OK" || !sawAuth {
		t.Fatalf("test status=%d body=%v sawAuth=%v", status, tested, sawAuth)
	}
	// Discover models.
	status, discovered, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/model-profiles/"+id+"/discover", map[string]any{})
	models, _ := discovered["models"].([]any)
	if status != 200 || len(models) != 2 || models[0] != "mock-model" {
		t.Fatalf("discover status=%d body=%v", status, discovered)
	}
	// Before probing, no unverified effort is sent to the model.
	prof, _, err := e.ProviderPoolFor("", "r", "t", id)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := prof.Complete(t.Context(), llmRequestForTest("hi")); err != nil {
		t.Fatal(err)
	}
	if got, _ := lastEffort.Load().(string); got != "" {
		t.Fatalf("unverified effort sent: %q", got)
	}
	// Probe high (supported) and low (rejected).
	status, probed, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/model-profiles/"+id+"/effort/probe", map[string]any{
		"efforts": []string{"high", "low"}, "thinking_type": "enabled",
	})
	if status != 200 {
		t.Fatalf("probe status=%d body=%v", status, probed)
	}
	verified, _ := probed["verified_efforts"].([]any)
	if len(verified) != 1 || verified[0] != "high" {
		t.Fatalf("verified efforts: %v", probed)
	}
	prof, _, _ = e.ProviderPoolFor("", "r", "t", id)
	if _, _, _, err := prof.Complete(t.Context(), llmRequestForTest("hi")); err != nil {
		t.Fatal(err)
	}
	if got, _ := lastEffort.Load().(string); got != "high" {
		t.Fatalf("verified effort not sent: %q", got)
	}
	// Update via write-only key rotation; response still never echoes it.
	status, updated, _ := phase4JSON(t, http.MethodPatch, srv.URL+"/api/v1/agent/model-profiles/"+id, map[string]any{
		"api_key": "rotated-secret-456", "max_tokens": 1024,
	})
	if status != 200 || strings.Contains(fmt.Sprint(updated), "rotated-secret-456") {
		t.Fatalf("update status=%d body=%v", status, updated)
	}
	if strings.Contains(fmt.Sprint(updated), "super-secret-key-123") {
		t.Fatalf("update echoed old key: %v", updated)
	}
	// Profile referenced by a session cannot be deleted; after session delete it can.
	sess, err := e.CreateSession("uses model", id)
	if err != nil {
		t.Fatal(err)
	}
	status, conflict, _ := phase4Request(t, http.MethodDelete, srv.URL+"/api/v1/agent/model-profiles/"+id, nil, "")
	if status != http.StatusConflict {
		t.Fatalf("delete in-use status=%d body=%v", status, conflict)
	}
	if err := e.DeleteSession(sess.ID); err != nil {
		t.Fatal(err)
	}
	status, deleted, _ := phase4Request(t, http.MethodDelete, srv.URL+"/api/v1/agent/model-profiles/"+id, nil, "")
	if status != 200 || deleted["deleted"] != true {
		t.Fatalf("delete status=%d body=%v", status, deleted)
	}
	// Audit entries never contain credentials.
	audit, _ := e.board.ListAgentAudit("", 500)
	auditBlob, _ := json.Marshal(audit)
	if strings.Contains(string(auditBlob), "super-secret-key-123") || strings.Contains(string(auditBlob), "rotated-secret-456") {
		t.Fatalf("audit leaked credential: %s", auditBlob)
	}
	// Effective resolution endpoint includes the hierarchy.
	status, effective, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/models/effective?agent_key=solver", nil, "")
	if status != 200 || effective["resolution"] == "" {
		t.Fatalf("effective status=%d body=%v", status, effective)
	}
}

// llmRequestForTest avoids verbose request literals in tests.
func llmRequestForTest(text string) llm.CompletionRequest {
	return llm.CompletionRequest{System: []string{"probe"}, Messages: []llm.Message{llm.UserText(text)}}
}

func TestPhase5ModelProfileCredentialRefsAndMaxRetries(t *testing.T) {
	t.Setenv("P5_REF_KEY", "env-secret-value")
	e, _ := phase3EngineWithSecrets(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	base := srv.URL + "/api/v1/agent/model-profiles"

	// (a) env: reference survives create, a full UI-style PATCH without api_key,
	// and a partial PATCH; supplying api_key still stores a new core secret.
	status, created, _ := phase4JSON(t, http.MethodPost, base, map[string]any{
		"id": "env-ref", "name": "Env Ref", "format": "openai",
		"base_url": "https://env.example.test/v1", "model": "env-model",
		"secret_name": "env:P5_REF_KEY",
	})
	if status != http.StatusCreated {
		t.Fatalf("create env-ref status=%d body=%v", status, created)
	}
	createdProfile, _ := created["profile"].(map[string]any)
	if createdProfile["credential_ref"] != "env:P5_REF_KEY" || createdProfile["has_api_key"] != true || createdProfile["configured"] != true {
		t.Fatalf("created env-ref profile: %v", created)
	}
	row, ok, err := e.board.GetAgentModelProfile("env-ref")
	if err != nil || !ok || row.SecretName != "env:P5_REF_KEY" {
		t.Fatalf("stored env-ref row: %+v ok=%v err=%v", row, ok, err)
	}

	// The Models page PATCHes the full draft (including secret_name) while editing
	// other fields; without api_key the stored env: reference must remain intact.
	status, updated, _ := phase4JSON(t, http.MethodPatch, base+"/env-ref", map[string]any{
		"id": "env-ref", "name": "Env Ref Renamed", "format": "openai",
		"base_url": "https://env.example.test/v1", "model": "env-model-2",
		"secret_name": "env:P5_REF_KEY", "context_window": 131072, "max_tokens": 4096,
		"request_timeout_ms": 120000, "max_retries": 0, "retry_interval_ms": 0,
		"priority": 100, "pool_enabled": true, "enabled": true,
		"rate_limit_per_sec": 0, "rate_limit_per_min": 0,
		"session_header_key": "", "cache_enabled": true,
	})
	if status != http.StatusOK {
		t.Fatalf("patch env-ref status=%d body=%v", status, updated)
	}
	patchedProfile, _ := updated["profile"].(map[string]any)
	if patchedProfile["credential_ref"] != "env:P5_REF_KEY" || patchedProfile["has_api_key"] != true {
		t.Fatalf("env reference lost after full patch: %v", updated)
	}
	// Omitting credential fields entirely must also keep the existing reference.
	status, kept, _ := phase4JSON(t, http.MethodPatch, base+"/env-ref", map[string]any{"max_tokens": 2048})
	if status != http.StatusOK {
		t.Fatalf("partial patch env-ref status=%d body=%v", status, kept)
	}
	keptProfile, _ := kept["profile"].(map[string]any)
	if keptProfile["credential_ref"] != "env:P5_REF_KEY" || keptProfile["has_api_key"] != true {
		t.Fatalf("env reference lost after partial patch: %v", kept)
	}
	// A write-only api_key takes precedence and rotates to a core secret reference.
	status, rotated, _ := phase4JSON(t, http.MethodPatch, base+"/env-ref", map[string]any{"api_key": "rotated-env-key-123"})
	if status != http.StatusOK || strings.Contains(fmt.Sprint(rotated), "rotated-env-key-123") {
		t.Fatalf("rotate env-ref status=%d body=%v", status, rotated)
	}
	rotatedProfile, _ := rotated["profile"].(map[string]any)
	if ref, _ := rotatedProfile["credential_ref"].(string); !strings.HasPrefix(ref, "secret:model-env-ref") {
		t.Fatalf("rotated credential_ref=%q", ref)
	}
	if row, ok, err := e.board.GetAgentModelProfile("env-ref"); err != nil || !ok || row.SecretName != "secret:model-env-ref" {
		t.Fatalf("stored rotated row: %+v ok=%v err=%v", row, ok, err)
	}

	// (b) max_retries: omitted on create defaults to 3; explicit 0 is preserved
	// across create, readback, update and omitted-field updates.
	status, defaulted, _ := phase4JSON(t, http.MethodPost, base, map[string]any{
		"id": "retries-default", "name": "Retries Default", "format": "openai",
		"base_url": "https://env.example.test/v1", "model": "m",
	})
	if status != http.StatusCreated || defaulted["profile"].(map[string]any)["max_retries"] != float64(3) {
		t.Fatalf("create default max_retries status=%d body=%v", status, defaulted)
	}
	if row, ok, err := e.board.GetAgentModelProfile("retries-default"); err != nil || !ok || row.MaxRetries != 3 {
		t.Fatalf("stored default max_retries row: %+v ok=%v err=%v", row, ok, err)
	}

	status, createdZero, _ := phase4JSON(t, http.MethodPost, base, map[string]any{
		"id": "retries-zero", "name": "Retries Zero", "format": "openai",
		"base_url": "https://env.example.test/v1", "model": "m", "max_retries": 0,
	})
	if status != http.StatusCreated || createdZero["profile"].(map[string]any)["max_retries"] != float64(0) {
		t.Fatalf("create max_retries=0 status=%d body=%v", status, createdZero)
	}
	if row, ok, err := e.board.GetAgentModelProfile("retries-zero"); err != nil || !ok || row.MaxRetries != 0 {
		t.Fatalf("stored max_retries=0 row: %+v ok=%v err=%v", row, ok, err)
	}
	status, fetched, _ := phase4Request(t, http.MethodGet, base+"/retries-zero", nil, "")
	if status != http.StatusOK || fetched["profile"].(map[string]any)["max_retries"] != float64(0) {
		t.Fatalf("get max_retries=0 status=%d body=%v", status, fetched)
	}
	// Updating unrelated fields must not turn 0 back into a default.
	status, keptZero, _ := phase4JSON(t, http.MethodPatch, base+"/retries-zero", map[string]any{"max_tokens": 1024})
	if status != http.StatusOK || keptZero["profile"].(map[string]any)["max_retries"] != float64(0) {
		t.Fatalf("patch unrelated field lost max_retries=0: status=%d body=%v", status, keptZero)
	}
	// Explicitly updating a default profile to 0 persists 0; later non-zero works.
	status, zeroed, _ := phase4JSON(t, http.MethodPatch, base+"/retries-default", map[string]any{"max_retries": 0})
	if status != http.StatusOK || zeroed["profile"].(map[string]any)["max_retries"] != float64(0) {
		t.Fatalf("update max_retries=0 status=%d body=%v", status, zeroed)
	}
	if row, ok, err := e.board.GetAgentModelProfile("retries-default"); err != nil || !ok || row.MaxRetries != 0 {
		t.Fatalf("stored updated max_retries=0 row: %+v ok=%v err=%v", row, ok, err)
	}
	status, five, _ := phase4JSON(t, http.MethodPatch, base+"/retries-default", map[string]any{"max_retries": 5})
	if status != http.StatusOK || five["profile"].(map[string]any)["max_retries"] != float64(5) {
		t.Fatalf("update max_retries=5 status=%d body=%v", status, five)
	}
}

func TestPhase5SessionPinAndCascadeDelete(t *testing.T) {
	e := testEngine(t, nil)
	root, err := e.CreateSession("root", "fake")
	if err != nil {
		t.Fatal(err)
	}
	childID := "s-child-p5"
	if err := e.board.CreateAgentSession(blackboard.AgentSession{
		ID: childID, Title: "child", ModelProfileID: "fake", Status: "idle", AgentKey: "solver",
		ParentSessionID: root.ID, RootSessionID: root.ID, Depth: 1, CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.ensureSessionDirs(childID); err != nil {
		t.Fatal(err)
	}
	other, err := e.CreateSession("other", "fake")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{e.sessionDir(root.ID), e.sessionDir(childID), e.sessionDir(other.ID)} {
		if err := os.WriteFile(filepath.Join(dir, "workspace", "note.txt"), []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// SetAgentSessionPinned returns (found, error).
	found, err := e.board.SetAgentSessionPinned(root.ID, true)
	if err != nil || !found {
		t.Fatalf("pin root: found=%v err=%v", found, err)
	}
	list, err := e.board.ListAgentSessions(10)
	if err != nil || len(list) < 2 || list[0].ID != root.ID || list[0].PinnedAt == 0 {
		t.Fatalf("pinned ordering: %+v err=%v", list, err)
	}
	// Running session deletion is refused.
	e.mu.Lock()
	e.active[root.ID] = &activeRun{runID: "fake-run"}
	e.mu.Unlock()
	if err := e.DeleteSession(root.ID); !errors.Is(err, ErrSessionBusy) {
		t.Fatalf("delete running root: %v", err)
	}
	e.mu.Lock()
	delete(e.active, root.ID)
	e.mu.Unlock()
	// Deleting root cascades to child only; unrelated session/dir stays.
	if err := e.DeleteSession(root.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.board.GetAgentSession(root.ID); ok {
		t.Fatal("root session still present")
	}
	if _, ok, _ := e.board.GetAgentSession(childID); ok {
		t.Fatal("child session still present")
	}
	if _, err := os.Stat(e.sessionDir(root.ID)); !os.IsNotExist(err) {
		t.Fatalf("root dir still exists: %v", err)
	}
	if _, err := os.Stat(e.sessionDir(childID)); !os.IsNotExist(err) {
		t.Fatalf("child dir still exists: %v", err)
	}
	if _, ok, _ := e.board.GetAgentSession(other.ID); !ok {
		t.Fatal("unrelated session was deleted")
	}
	if _, err := os.Stat(filepath.Join(e.sessionDir(other.ID), "workspace", "note.txt")); err != nil {
		t.Fatalf("unrelated files deleted: %v", err)
	}
}

func TestPhase5PromptVariablesPrefixAndRuntimeRendering(t *testing.T) {
	now1 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	now2 := now1.Add(2 * time.Hour)
	sess := blackboard.AgentSession{ID: "s", AgentKey: "solver", CreatedAt: now1.Unix()}
	vars1 := rolePromptVarsFor(sess, "solver", "/ws", now1)
	vars2 := rolePromptVarsFor(sess, "solver", "/ws", now2)
	if vars1.Now != vars2.Now || vars1.NowTurn == vars2.NowTurn {
		t.Fatalf("Now must be pinned and NowTurn live: %+v / %+v", vars1, vars2)
	}
	stable := "ROLE {{.AgentKey}} {{.Now}} {{.Workspace}}"
	p1, err := buildRoleSystemPromptWithVars(stable, "solver", "s", "/ws", "/up", "/res", nil, vars1)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := buildRoleSystemPromptWithVars(stable, "solver", "s", "/ws", "/up", "/res", nil, vars2)
	if err != nil {
		t.Fatal(err)
	}
	if p1 != p2 || strings.Contains(p1, "{{") || !strings.Contains(p1, "ROLE solver") {
		t.Fatalf("stable prefix differed or template unresolved:\n%s\n---\n%s", p1, p2)
	}
	turn := "ROLE {{.AgentKey}} {{.NowTurn}}"
	t1, _ := buildRoleSystemPromptWithVars(turn, "solver", "s", "/ws", "/up", "/res", nil, vars1)
	t2, _ := buildRoleSystemPromptWithVars(turn, "solver", "s", "/ws", "/up", "/res", nil, vars2)
	if t1 == t2 || !strings.Contains(t1, vars1.NowTurn) {
		t.Fatalf("NowTurn should refresh per turn")
	}
	for _, bad := range []string{"{{.Unknown}}", "{{.Now"} {
		if err := validateRolePromptTemplate(bad); err == nil {
			t.Fatalf("template %q should be rejected", bad)
		}
		fallback, rerr := renderRolePromptTemplate(bad, vars1)
		if rerr == nil || fallback != defaultRolePrompt {
			t.Fatalf("fallback for %q: %q err=%v", bad, fallback, rerr)
		}
	}
	if err := validateRolePromptTemplate(stable); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
	// Preview returns the variable catalogue and deterministic sample values.
	e := testEngine(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	status, preview, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/prompt/preview", map[string]any{
		"system_prompt": "PV {{.AgentKey}} {{.Now}} {{.Workspace}}",
	})
	if status != 200 || preview["variables_supported"] != true {
		t.Fatalf("preview status=%d body=%v", status, preview)
	}
	effective, _ := preview["effective_prompt"].(string)
	if !strings.Contains(effective, "PV solver") || strings.Contains(effective, "{{.") {
		t.Fatalf("preview did not render variables: %s", effective[:minInt(len(effective), 200)])
	}
	samples, _ := preview["sample_values"].(map[string]any)
	if samples["AgentKey"] != "solver" || samples["Now"] == "" || samples["Workspace"] == "" {
		t.Fatalf("sample values: %v", samples)
	}
	if code, body, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/prompt/preview", map[string]any{
		"system_prompt": "bad {{.Nope}}",
	}); code != http.StatusBadRequest {
		t.Fatalf("invalid preview template not rejected: %d %v", code, body)
	}
	// Runtime rendering: a real provider request must contain the rendered role
	// prompt (never the template) for a full native run.
	p5SetModelKey(t)
	e2, _ := phase3EngineWithSecrets(t, nil)
	var systems []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		for _, item := range body["messages"].([]any) {
			m := item.(map[string]any)
			if m["role"] == "system" {
				systems = append(systems, fmt.Sprint(m["content"]))
			}
		}
		p5OpenAIComplete(w, "done")
	}))
	defer server.Close()
	p5AddProfile(t, e2, "runtime-p", server.URL+"/v1", "mock", nil)
	role, _, _ := e2.board.GetAgentRole("writeup")
	role.SystemPrompt = "RUNTIME-{{.AgentKey}}-{{.Workspace}}"
	if _, _, err := e2.board.SaveAgentRoleVersioned(role, "prompt vars", "test"); err != nil {
		t.Fatal(err)
	}
	sess2, err := e2.CreateSessionWithRole("runtime", "runtime-p", "writeup")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e2.SendMessage(sess2.ID, SendMessageInput{Content: "please answer"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, "runtime run finish", func() bool {
		run, ok, _ := e2.board.GetLatestAgentRun(sess2.ID)
		return ok && run.EndedAt > 0
	})
	if len(systems) == 0 || !strings.Contains(strings.Join(systems, "\n"), "RUNTIME-writeup-") || strings.Contains(strings.Join(systems, "\n"), "{{.") {
		t.Fatalf("runtime did not render prompt template: %v", systems)
	}
}

func TestPhase5SideQuestionsIsolatedNoToolsAndCancel(t *testing.T) {
	p5SetModelKey(t)
	e, _ := phase3EngineWithSecrets(t, nil)
	var sawTools bool
	var sawSystem string
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		if _, ok := body["tools"]; ok {
			sawTools = true
		}
		if msgs, ok := body["messages"].([]any); ok {
			for _, item := range msgs {
				m := item.(map[string]any)
				if m["role"] == "system" {
					sawSystem += fmt.Sprint(m["content"])
				}
			}
		}
		p5OpenAIComplete(w, "BTW-ANSWER")
	}))
	defer server.Close()
	p5AddProfile(t, e, "btw-model", server.URL+"/v1", "mock", nil)
	sess, err := e.CreateSessionWithRole("btw", "btw-model", "writeup")
	if err != nil {
		t.Fatal(err)
	}
	approval := blackboard.AgentApproval{
		ID: "apr-btw", SessionID: sess.ID, ToolName: "Shell", InputJSON: `{"command":"cat /tmp/x","api_key":"sk-1234567890abcdefXYZ"}`,
		Summary: "run shell", Status: "pending", Risk: "high", Rule: "default", DetailJSON: `{"source":"test"}`,
		CreatedAt: time.Now().Unix(),
	}
	if err := e.board.CreateAgentApproval(approval); err != nil {
		t.Fatal(err)
	}
	// Pre-existing side-question history is bounded and included in context.
	for i := 0; i < 25; i++ {
		q := blackboard.AgentSideQuestion{
			ID: fmt.Sprintf("btw-old-%02d", i), SessionID: sess.ID, Question: fmt.Sprintf("old q %d", i),
			Answer: fmt.Sprintf("old a %d", i), Status: "completed", UsageJSON: "{}",
			CreatedAt: int64(1000 + i), UpdatedAt: int64(1000 + i), CompletedAt: int64(1000 + i),
		}
		if err := e.board.CreateAgentSideQuestion(q); err != nil {
			t.Fatal(err)
		}
	}
	q, err := e.StartSideQuestion(sess.ID, approval.ID, "为什么需要审批？")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "side question completion", func() bool {
		got, ok, _ := e.board.GetAgentSideQuestion(q.ID)
		return ok && got.Status == "completed"
	})
	got, _, _ := e.board.GetAgentSideQuestion(q.ID)
	if got.Answer != "BTW-ANSWER" || got.Model != "mock" {
		t.Fatalf("side question result: %+v", got)
	}
	if sawTools || calls.Load() != 1 {
		t.Fatalf("side question used tools=%v calls=%d", sawTools, calls.Load())
	}
	if !strings.Contains(sawSystem, "run shell") || !strings.Contains(sawSystem, "Shell") {
		t.Fatalf("approval snapshot missing from context: %s", sawSystem)
	}
	if strings.Contains(sawSystem, "sk-1234567890abcdefXYZ") {
		t.Fatalf("credential leaked into side-question context: %s", sawSystem)
	}
	if strings.Count(sawSystem, "old q ") > 20 {
		t.Fatalf("history exceeded 20 entries: %d", strings.Count(sawSystem, "old q "))
	}
	if strings.Contains(sawSystem, "old q 0 ") || strings.Contains(sawSystem, "old q 1 ") {
		t.Fatalf("history was not bounded to the most recent entries")
	}
	// Main session facts/transcript/usage are untouched.
	turns, _ := e.board.ListAgentTurns(sess.ID, 10)
	if len(turns) != 0 {
		t.Fatalf("side question created main turns: %+v", turns)
	}
	msgs, _ := e.board.ListAgentMessages(sess.ID, 0, 10)
	if len(msgs) != 0 {
		t.Fatalf("side question wrote transcript messages: %+v", msgs)
	}
	usage, _ := e.board.ListAgentModelUsage(sess.ID, 10)
	if len(usage) != 0 {
		t.Fatalf("side question polluted main session usage: %+v", usage)
	}
	globalUsage, _ := e.board.ListAgentModelUsage("", 50)
	foundGlobal := false
	for _, u := range globalUsage {
		if u.RunID == "btw-"+q.ID && u.Status == "ok" {
			foundGlobal = true
		}
	}
	if !foundGlobal {
		t.Fatalf("side question usage not recorded independently")
	}
	audit, _ := e.board.ListAgentAudit(sess.ID, 200)
	sawAudit := false
	for _, entry := range audit {
		if entry.Action == "side_question.completed" {
			sawAudit = true
		}
	}
	if !sawAudit {
		t.Fatal("side question completion not audited")
	}
	if strings.Contains(fmt.Sprint(audit), "sk-1234567890abcdefXYZ") {
		t.Fatal("audit leaked approval credential")
	}

	// Concurrency limit + cancel/timeout status.
	slow := make(chan struct{})
	slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-slow:
			p5OpenAIComplete(w, "late")
		case <-r.Context().Done():
		}
	}))
	defer slowServer.Close()
	defer close(slow)
	p5AddProfile(t, e, "btw-slow", slowServer.URL+"/v1", "mock", nil)
	slowSess, err := e.CreateSession("slow", "btw-slow")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.StartSideQuestion(slowSess.ID, "", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.StartSideQuestion(slowSess.ID, "", "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.StartSideQuestion(slowSess.ID, "", "third"); !errors.Is(err, ErrSideQuestionBusy) {
		t.Fatalf("third concurrent side question: %v", err)
	}
	var activeID string
	waitFor(t, 3*time.Second, "slow running", func() bool {
		items, _ := e.board.ListAgentSideQuestions(slowSess.ID, 10)
		for _, item := range items {
			if item.Status == "running" {
				activeID = item.ID
				return true
			}
		}
		return false
	})
	e.btwMu.Lock()
	cancel := e.btwCancels[activeID]
	e.btwMu.Unlock()
	if cancel != nil {
		cancel()
	}
	waitFor(t, 3*time.Second, "side question cancelled", func() bool {
		item, ok, _ := e.board.GetAgentSideQuestion(activeID)
		return ok && item.Status == "cancelled"
	})
	// API list/get/clear works.
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	code, listed, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+sess.ID+"/side-questions", nil, "")
	if code != 200 || len(listed["side_questions"].([]any)) == 0 {
		t.Fatalf("list side questions: %d %v", code, listed)
	}
	code, cleared, _ := phase4Request(t, http.MethodDelete, srv.URL+"/api/v1/agent/sessions/"+sess.ID+"/side-questions", nil, "")
	if code != 200 || cleared["cleared"] != true {
		t.Fatalf("clear side questions: %d %v", code, cleared)
	}
}

func TestPhase5ArchiveSafetyAndAutoTrigger(t *testing.T) {
	e := testEngine(t, func(c *Config) { c.ArchiveThreshold = time.Hour })
	sess, err := e.CreateSession("archive", "fake")
	if err != nil {
		t.Fatal(err)
	}
	base := e.sessionDir(sess.ID)
	mustWrite := func(rel, content string) {
		path := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("workspace/hello.txt", "hello archive")
	mustWrite("uploads/challenge.txt", "upload")
	mustWrite("artifacts/tool.png", "artifact")
	mustWrite("WRITEUP.md", "# writeup")
	mustWrite(".env", "API_KEY=sk-1234567890abcdef")
	mustWrite("workspace/.hidden", "hidden")
	mustWrite("workspace/node_modules/pkg/index.js", "node")
	mustWrite(".research/state.json", `{"objective":"secret research"}`)
	mustWrite("transcript/main.jsonl", `{"secret":"transcript"}`)
	mustWrite("workspace/copied-secret.txt", "api_key: sk-1234567890abcdef")
	outside := filepath.Join(e.cfg.ArchiveDir, "outside.txt")
	_ = os.MkdirAll(e.cfg.ArchiveDir, 0o755)
	mustWriteOutside := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWriteOutside(outside, "outside")
	if err := os.Symlink(outside, filepath.Join(base, "workspace", "link.txt")); err != nil {
		t.Fatal(err)
	}
	archive, err := e.CreateArchive(sess.ID, "explicit")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(filepath.Join(e.archiveDir(), archive.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"manifest.json", "SUMMARY.md", "workspace/hello.txt", "uploads/challenge.txt", "artifacts/tool.png", "WRITEUP.md"} {
		if !names[want] {
			t.Fatalf("archive missing %s: %v", want, names)
		}
	}
	for _, banned := range []string{".env", "workspace/.hidden", "workspace/node_modules/pkg/index.js", ".research/state.json", "transcript/main.jsonl", "workspace/copied-secret.txt", "workspace/link.txt"} {
		if names[banned] {
			t.Fatalf("archive included excluded path %s", banned)
		}
	}
	if archive.ItemCount < 4 || archive.SHA256 == "" || archive.SizeBytes <= 0 {
		t.Fatalf("archive metadata: %+v", archive)
	}
	// Automatic duration + timeout triggers and 60s dedupe.
	start := time.Now().Add(-2 * time.Hour)
	e.maybeAutoArchive(sess.ID, "completed", "", start, time.Now())
	archives, _ := e.board.ListAgentArchives(sess.ID)
	sawDuration := false
	for _, item := range archives {
		if item.Reason == "duration" {
			sawDuration = true
		}
	}
	if len(archives) != 2 || !sawDuration {
		t.Fatalf("auto duration archive: %+v", archives)
	}
	// API list/download/delete.
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	code, listed, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/archives?session_id="+sess.ID, nil, "")
	if code != 200 || len(listed["archives"].([]any)) != 2 {
		t.Fatalf("list archives: %d %v", code, listed)
	}
	resp, err := http.Get(srv.URL + "/api/v1/agent/archives/" + archive.ID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" || len(body) == 0 {
		t.Fatalf("download archive: status=%d type=%q bytes=%d", resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
	}
	code, deleted, _ := phase4Request(t, http.MethodDelete, srv.URL+"/api/v1/agent/archives/"+archive.ID, nil, "")
	if code != 200 || deleted["deleted"] != true {
		t.Fatalf("delete archive: %d %v", code, deleted)
	}
	if _, err := os.Stat(filepath.Join(e.archiveDir(), archive.Filename)); !os.IsNotExist(err) {
		t.Fatalf("archive file not removed: %v", err)
	}
	// Explicit timeout reason works even with zero duration.
	timeoutArchive, err := e.CreateArchive(sess.ID, "timeout")
	if err != nil || timeoutArchive.Reason != "timeout" {
		t.Fatalf("timeout archive: %+v err=%v", timeoutArchive, err)
	}
}

func TestPhase5CTFdImportAndLibraryJSONExport(t *testing.T) {
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	var tokenSeen, cookieSeen bool
	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/challenges/7":
			if r.Header.Get("Authorization") == "Token ctfd-secret-token" {
				tokenSeen = true
			}
			if r.Header.Get("Cookie") == "session=ctfd-cookie" {
				cookieSeen = true
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"id": 7, "name": "Fixture Challenge", "description": "Solve <b>this</b>",
					"category": "misc", "type": "standard", "connection_info": "nc host 1337",
					"files": []string{serverURL + "/files/chall.bin"}, "tags": []string{"fixture"},
				},
			})
		case "/files/chall.bin":
			if r.Header.Get("Authorization") != "Token ctfd-secret-token" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Disposition", `attachment; filename="chall.bin"`)
			_, _ = w.Write([]byte("CTFD-FILE-CONTENT"))
		default:
			http.NotFound(w, r)
		}
	}))
	serverURL = server.URL
	defer server.Close()
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	code, imported, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/library/import/ctfd", map[string]any{
		"base_url": server.URL, "challenge_id": "7", "token": "ctfd-secret-token", "cookie": "session=ctfd-cookie",
	})
	if code != http.StatusCreated {
		t.Fatalf("ctfd import status=%d body=%v", code, imported)
	}
	challenge := imported["challenge"].(map[string]any)
	id := challenge["id"].(string)
	if challenge["title"] != "Fixture Challenge" || challenge["category"] != "misc" {
		t.Fatalf("imported challenge: %v", challenge)
	}
	if !strings.Contains(challenge["description"].(string), "连接信息") || !strings.Contains(challenge["description"].(string), "nc host 1337") {
		t.Fatalf("connection info missing: %v", challenge["description"])
	}
	files := challenge["files"].([]any)
	if len(files) != 1 || files[0].(map[string]any)["name"] != "chall.bin" {
		t.Fatalf("imported files: %v", files)
	}
	if !tokenSeen || !cookieSeen {
		t.Fatalf("CTFd credentials not sent: token=%v cookie=%v", tokenSeen, cookieSeen)
	}
	if strings.Contains(fmt.Sprint(imported), "ctfd-secret-token") || strings.Contains(fmt.Sprint(imported), "ctfd-cookie") {
		t.Fatalf("import response leaked credentials: %v", imported)
	}
	// File content is stored in the core-owned library.
	resp, err := http.Get(srv.URL + "/api/v1/agent/library/" + id + "/files/chall.bin?inline=1")
	if err != nil {
		t.Fatal(err)
	}
	fileBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(fileBody) != "CTFD-FILE-CONTENT" {
		t.Fatalf("library file: %d %q", resp.StatusCode, fileBody)
	}
	// Export to JSON and re-import under a new title.
	code, exported, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/library/"+id+"/export", nil, "")
	if code != 200 {
		t.Fatalf("export status=%d body=%v", code, exported)
	}
	if exported["format"] != "cobble-library-v1" {
		t.Fatalf("export format: %v", exported["format"])
	}
	filesOut := exported["files"].([]any)
	if len(filesOut) != 1 {
		t.Fatalf("export files: %v", filesOut)
	}
	encoded, _ := filesOut[0].(map[string]any)["content_base64"].(string)
	decoded, _ := base64.StdEncoding.DecodeString(encoded)
	if string(decoded) != "CTFD-FILE-CONTENT" {
		t.Fatalf("export content mismatch: %q", decoded)
	}
	// Existing JSON import accepts the exported bundle (extra format key ignored).
	code, importedAgain, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/library/import", map[string]any{
		"title": strings.ToUpper("Fixture Challenge copy"), "description": exported["description"],
		"source": exported["source"], "category": exported["category"], "flag_format": exported["flag_format"],
		"tags": exported["tags"], "files": exported["files"],
	})
	if code != http.StatusCreated {
		t.Fatalf("re-import exported bundle status=%d body=%v", code, importedAgain)
	}
	// Audit and persistent state never contain the credentials.
	audit, _ := e.board.ListAgentAudit("", 500)
	blob, _ := json.Marshal(audit)
	if strings.Contains(string(blob), "ctfd-secret-token") || strings.Contains(string(blob), "ctfd-cookie") {
		t.Fatalf("audit leaked CTFd credentials: %s", blob)
	}
}

func TestPhase5CTFdImportRespectsNetworkPolicy(t *testing.T) {
	e := phase3Engine(t, nil) // private network blocked by default
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"success":true,"data":{"name":"x"}}`)
	}))
	defer server.Close()
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	code, body, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/library/import/ctfd", map[string]any{
		"base_url": server.URL, "challenge_id": "1",
	})
	if code != http.StatusBadGateway {
		t.Fatalf("blocked CTFd import status=%d body=%v", code, body)
	}
	if !strings.Contains(fmt.Sprint(body), "network policy") {
		t.Fatalf("missing network policy reason: %v", body)
	}
}

var _ = bytes.MinRead

func TestPhase5FridaCoreSessionAdapterContract(t *testing.T) {
	e := phase3Engine(t, nil)
	addAllowRule(t, e, "allow-frida", "frida_*", "", 100)
	solver, err := e.CreateSessionWithRole("frida contract", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	runner := newFakeFridaRunner()
	installFakeFrida(t, e, runner)
	out := p3Execute(t, e, solver.ID, "frida_start", `{"package_name":"com.example.fixture"}`)
	if out.IsError || out.ToolRunID == "" || !strings.Contains(out.Output, "server_running: true") {
		t.Fatalf("frida_start must run through ToolBroker and report the real server state: %+v", out)
	}
	// The preflight/ps subset remains available through the same ToolBroker path.
	preflight := p3Execute(t, e, solver.ID, "frida_preflight", `{"package_name":"com.example.fixture"}`)
	if preflight.ToolRunID == "" {
		t.Fatalf("frida_preflight did not go through ToolBroker: %+v", preflight)
	}
}
