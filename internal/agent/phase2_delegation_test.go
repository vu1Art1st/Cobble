package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

func childTask(prefix string, t *testing.T, steps []map[string]any) string {
	return prefix + "\n" + planMessage(t, steps)
}

func waitDelegationEvent(t *testing.T, e *Engine, sessionID, subtype string) int {
	t.Helper()
	events, _ := e.board.ListAgentEvents(sessionID, 0, 2000)
	n := 0
	for _, ev := range events {
		if ev.Type == subtype {
			n++
		}
	}
	return n
}

func TestDelegationParallelWaitAndCompletion(t *testing.T) {
	e := testEngine(t, nil)
	root, err := e.CreateSessionWithRole("command root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	taskA := childTask("solve direction A", t, []map[string]any{
		toolStep("Write", map[string]any{"file_path": "workspace/a.txt", "content": "A"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "A done", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	taskB := childTask("solve direction B", t, []map[string]any{
		toolStep("Write", map[string]any{"file_path": "workspace/b.txt", "content": "B"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "B done", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	msg := planMessage(t, []map[string]any{
		toolStep("delegate_agents", map[string]any{"tasks": []map[string]any{
			{"agent_key": "solver", "task": taskA},
			{"agent_key": "solver", "task": taskB},
		}}),
		// wait_agents returns as soon as ANY result is ready; the other child may
		// still be running, so collect a second time before sealing completion.
		toolStep("wait_agents", map[string]any{"timeout_seconds": 10}),
		toolStep("wait_agents", map[string]any{"timeout_seconds": 10}),
		toolStep("Write", map[string]any{"file_path": "workspace/parent.txt", "content": "parent"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "children converged", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	_, runID := sendPlan(t, e, root.ID, msg)
	run := waitRunEnded(t, e, runID, 20*time.Second)
	if run.Status != "completed" {
		events, _ := e.board.ListAgentEvents(root.ID, 0, 2000)
		var tail []string
		for _, ev := range events {
			tail = append(tail, ev.Type+":"+researchClip(ev.PayloadJSON, 200))
		}
		t.Fatalf("root run: %+v\nevents:\n%s", run, strings.Join(tail, "\n"))
	}
	children, err := e.board.ListAgentChildren(root.ID)
	if err != nil || len(children) != 2 {
		t.Fatalf("children: %+v err=%v", children, err)
	}
	for _, c := range children {
		if c.ParentSessionID != root.ID || c.AgentKey != "solver" || c.Depth != 1 || c.RootSessionID != root.ID {
			t.Fatalf("child fields: %+v", c)
		}
	}
	runs, _ := e.board.ListRunningAgentRuns()
	if len(runs) != 0 {
		t.Fatalf("orphan runs after completion: %+v", runs)
	}
	// wait_agents result delivered both children with completed state and results.
	toolRuns, _ := e.board.ListAgentToolRuns(root.ID, 100)
	var waitOuts []string
	for _, tr := range toolRuns {
		if tr.ToolName == "wait_agents" {
			waitOuts = append(waitOuts, tr.Output)
		}
	}
	sawBoth := false
	for _, out := range waitOuts {
		if strings.Contains(out, `"state":"completed"`) && strings.Contains(out, "A done") && strings.Contains(out, "B done") {
			sawBoth = true
		}
	}
	if !sawBoth {
		t.Fatalf("wait_agents outputs did not deliver both completed children: %v", waitOuts)
	}
	delegations, _ := e.board.ListAgentDelegationsByParent(root.ID)
	if len(delegations) != 2 {
		t.Fatalf("delegations: %+v", delegations)
	}
	for _, d := range delegations {
		if d.State != "completed" || !d.Delivered {
			t.Fatalf("delegation not delivered/completed: %+v", d)
		}
	}
	if n := waitDelegationEvent(t, e, root.ID, "delegation.created"); n < 2 {
		t.Fatalf("delegation.created events: %d", n)
	}
	if n := waitDelegationEvent(t, e, root.ID, "delegation.updated"); n < 2 {
		t.Fatalf("delegation.updated events: %d", n)
	}
	wfRow, ok, _ := e.board.GetAgentWorkflowRun(root.ID)
	if !ok || wfRow.State != "completed" || wfRow.ModelCalls <= 0 || wfRow.ModelCalls > e.cfg.CallBudget {
		t.Fatalf("workflow row: %+v ok=%v", wfRow, ok)
	}
	// Children API returns views with results and no pending approvals.
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/v1/agent/sessions/" + root.ID + "/children")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("children API: %v %v", resp, err)
	}
	var childrenAPI struct {
		Children []childSessionView `json:"children"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&childrenAPI)
	resp.Body.Close()
	if len(childrenAPI.Children) != 2 {
		t.Fatalf("children API returned %d", len(childrenAPI.Children))
	}
	for _, c := range childrenAPI.Children {
		if c.AgentKey != "solver" || c.State != "completed" || c.Result == "" {
			t.Fatalf("child API view: %+v", c)
		}
	}
}

func TestDelegationPendingChildBlocksCompletionAndRootDrains(t *testing.T) {
	e := testEngine(t, nil)
	root, err := e.CreateSessionWithRole("pending root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	blocking := childTask("block on approval", t, []map[string]any{
		toolStep("Shell", map[string]any{"command": "sleep 30"}),
		textStep("never reached"),
	})
	msg := planMessage(t, []map[string]any{
		toolStep("Write", map[string]any{"file_path": "workspace/p.txt", "content": "p"}),
		toolStep("delegate_agents", map[string]any{"tasks": []map[string]any{{"agent_key": "solver", "task": blocking}}}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "premature", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
		textStep("checkpoint"),
	})
	_, runID := sendPlan(t, e, root.ID, msg)
	run := waitRunEnded(t, e, runID, 20*time.Second)
	if run.Status != "stalled" {
		// The child remains pending, so completion must be rejected; the scripted
		// model then ends with text-only continuations and reaches stalled.
		events, _ := e.board.ListAgentEvents(root.ID, 0, 2000)
		var tail []string
		for _, ev := range events {
			tail = append(tail, ev.Type+":"+researchClip(ev.PayloadJSON, 200))
		}
		t.Fatalf("root run: %+v\nevents:\n%s", run, strings.Join(tail, "\n"))
	}
	toolRuns, _ := e.board.ListAgentToolRuns(root.ID, 100)
	foundPending := false
	for _, tr := range toolRuns {
		if tr.ToolName == "research_status" && tr.Status == "failed" && strings.Contains(tr.Output, "尚在执行或结果尚未收取") {
			foundPending = true
		}
	}
	if !foundPending {
		t.Fatalf("research_status did not reject due to pending child: %+v", toolRuns)
	}
	// Root end drained all descendants: no running runs remain.
	deadline := time.Now().Add(5 * time.Second)
	for {
		runs, _ := e.board.ListRunningAgentRuns()
		if len(runs) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("orphan runs after root end: %+v", runs)
		}
		time.Sleep(25 * time.Millisecond)
	}
	children, _ := e.board.ListAgentChildren(root.ID)
	if len(children) != 1 {
		t.Fatalf("children: %+v", children)
	}
	childRun, ok, _ := e.board.GetLatestAgentRun(children[0].ID)
	if !ok || childRun.Status == "running" || childRun.Status == "" {
		t.Fatalf("child run after drain: %+v ok=%v", childRun, ok)
	}
}

func TestDelegationCancelChildThenComplete(t *testing.T) {
	e := testEngine(t, nil)
	root, err := e.CreateSessionWithRole("cancel root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	blocking := childTask("block", t, []map[string]any{
		toolStep("Shell", map[string]any{"command": "sleep 30"}),
	})
	msg := planMessage(t, []map[string]any{
		toolStep("delegate_agents", map[string]any{"tasks": []map[string]any{{"agent_key": "solver", "task": blocking}}}),
		toolStep("cancel_agent", map[string]any{"id": "__LAST_CHILD_SESSION_ID__"}),
		toolStep("wait_agents", map[string]any{"timeout_seconds": 5}),
		toolStep("Write", map[string]any{"file_path": "workspace/after.txt", "content": "after"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "cancelled branch and completed", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	_, runID := sendPlan(t, e, root.ID, msg)
	run := waitRunEnded(t, e, runID, 20*time.Second)
	if run.Status != "completed" {
		events, _ := e.board.ListAgentEvents(root.ID, 0, 2000)
		var tail []string
		for _, ev := range events {
			tail = append(tail, ev.Type+":"+researchClip(ev.PayloadJSON, 200))
		}
		t.Fatalf("root run: %+v\nevents:\n%s", run, strings.Join(tail, "\n"))
	}
	children, _ := e.board.ListAgentChildren(root.ID)
	if len(children) != 1 {
		t.Fatalf("children: %+v", children)
	}
	d, ok, _ := e.board.GetAgentDelegation(children[0].ID)
	if !ok || d.State != "cancelled" || !d.Delivered {
		t.Fatalf("delegation after cancel: %+v ok=%v", d, ok)
	}
	childRun, _, _ := e.board.GetLatestAgentRun(children[0].ID)
	if childRun.Status != "cancelled" {
		t.Fatalf("child run status: %+v", childRun)
	}
	// Non-child cancellation via API is rejected.
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/api/v1/agent/sessions/"+children[0].ID+"/children/"+root.ID+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-child cancel status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestDelegationRoleAndTaskRestrictions(t *testing.T) {
	e := testEngine(t, nil)
	// solver cannot call delegate_agents (command only).
	sess, err := e.CreateSessionWithRole("solver no parallel", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	// The tool is not even registered for solver; a forged direct broker call is
	// also rejected by the executor role check.
	for _, tl := range BuildTools(e.broker, sess.ID, "r", "t", "l", "solver") {
		if tl.Name() == "delegate_agents" {
			t.Fatal("delegate_agents must not be visible to solver")
		}
	}
	out := runCall(t, e, sess.ID, "delegate_agents", `{"tasks":[{"agent_key":"solver","task":"x"}]}`)
	if !out.IsError || !strings.Contains(out.Output, "仅 command") {
		t.Fatalf("solver delegate_agents not rejected: %+v", out)
	}
	msg := planMessage(t, []map[string]any{
		toolStep("Write", map[string]any{"file_path": "workspace/s.txt", "content": "s"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "done", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	_, runID := sendPlan(t, e, sess.ID, msg)
	run := waitRunEnded(t, e, runID, 15*time.Second)
	if run.Status != "completed" {
		t.Fatalf("solver run: %+v", run)
	}
	toolRuns, _ := e.board.ListAgentToolRuns(sess.ID, 100)

	// command cannot delegate to itself; duplicate tasks are rejected.
	cmd, err := e.CreateSessionWithRole("command restrictions", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	dup := childTask("same", t, []map[string]any{textStep("x")})
	msg = planMessage(t, []map[string]any{
		toolStep("delegate_agent", map[string]any{"agent_key": "command", "task": "self"}),
		toolStep("delegate_agents", map[string]any{"tasks": []map[string]any{
			{"agent_key": "solver", "task": dup},
			{"agent_key": "solver", "task": dup},
		}}),
		toolStep("Write", map[string]any{"file_path": "workspace/c.txt", "content": "c"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "done", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	_, runID = sendPlan(t, e, cmd.ID, msg)
	run = waitRunEnded(t, e, runID, 15*time.Second)
	if run.Status != "completed" {
		t.Fatalf("command run: %+v", run)
	}
	toolRuns, _ = e.board.ListAgentToolRuns(cmd.ID, 100)
	gotSelf, gotDup := false, false
	for _, tr := range toolRuns {
		if tr.ToolName == "delegate_agent" && tr.Status == "failed" && strings.Contains(tr.Output, "自身") {
			gotSelf = true
		}
		if tr.ToolName == "delegate_agents" && tr.Status == "failed" && strings.Contains(tr.Output, "distinct solver") {
			gotDup = true
		}
	}
	if !gotSelf || !gotDup {
		t.Fatalf("restrictions not enforced: self=%v dup=%v runs=%+v", gotSelf, gotDup, toolRuns)
	}
}

func TestDelegationCapacityDepthAndSelfDirect(t *testing.T) {
	e := testEngine(t, nil)
	root, err := e.CreateSessionWithRole("capacity root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	wf := newWorkflow(root.ID, context.Background(), func() {}, time.Now().Add(time.Hour), 100000)
	parentAr := &activeRun{sessionID: root.ID, runID: "r-direct", workflow: wf, ctx: wf.ctx, role: "command"}
	// Self-role delegation rejected.
	if _, err := e.startDelegatedChild(parentAr, root, "command", "self"); err == nil || !strings.Contains(err.Error(), "自身") {
		t.Fatalf("self delegation: %v", err)
	}
	// Depth 4 rejected.
	deep := root
	for i := 1; i <= 4; i++ {
		deep = createDirectChildSession(t, e, deep, "command")
	}
	if _, err := e.startDelegatedChild(parentAr, deep, "solver", "too deep"); err == nil || !strings.Contains(err.Error(), "深度") {
		t.Fatalf("depth limit: %v", err)
	}
	// 8 active capacity, then total 24 capacity.
	var jobs []*job
	var wgJobs []*job
	for round := 0; round < 3; round++ {
		for i := 0; i < 8; i++ {
			task := "blocking task " + newID("k")
			j, err := e.startDelegatedChild(parentAr, root, "solver", task)
			if err != nil {
				t.Fatalf("round %d spawn %d: %v", round, i, err)
			}
			jobs = append(jobs, j)
		}
		if round == 0 {
			if _, err := e.startDelegatedChild(parentAr, root, "solver", "exceeds active capacity"); err == nil || !strings.Contains(err.Error(), "上限") {
				t.Fatalf("active capacity not enforced: %v", err)
			}
		}
		for _, j := range jobs {
			j.cancel(context.Canceled)
		}
		for _, j := range jobs {
			<-j.done
		}
		wgJobs = append(wgJobs, jobs...)
		jobs = nil
	}
	if _, err := e.startDelegatedChild(parentAr, root, "solver", "exceeds total capacity"); err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("total capacity not enforced: %v", err)
	}
	wf.wg.Wait()
	if len(wgJobs) != 24 {
		t.Fatalf("expected 24 completed child jobs, got %d", len(wgJobs))
	}
	runs, _ := e.board.ListRunningAgentRuns()
	if len(runs) != 0 {
		t.Fatalf("orphan runs: %+v", runs)
	}
}

func TestChildAncestorReadOnlyAndWriteupArtifacts(t *testing.T) {
	e := testEngine(t, nil)
	root, err := e.CreateSessionWithRole("ancestor root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	// Root material and evidence (owned by root).
	rootDoc := filepath.Join(e.sessionDir(root.ID), "workspace", "root_material.txt")
	if err := os.WriteFile(rootDoc, []byte("root secret material\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runCall(t, e, root.ID, "Write", `{"file_path":"workspace/root_evidence.txt","content":"root evidence"}`)
	absRootFile := filepath.Join(e.sessionDir(root.ID), "workspace", "root_evidence.txt")
	childPlan := childTask("inspect ancestor material", t, []map[string]any{
		toolStep("Read", map[string]any{"file_path": rootDoc}),
		toolStep("Write", map[string]any{"file_path": "workspace/own.txt", "content": "own"}),
		toolStep("Write", map[string]any{"file_path": absRootFile, "content": "must fail"}),
		toolStep("Write", map[string]any{"file_path": "workspace/own2.txt", "content": "own2"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "child done", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	msg := planMessage(t, []map[string]any{
		toolStep("delegate_agent", map[string]any{"agent_key": "solver", "task": childPlan}),
		toolStep("Write", map[string]any{"file_path": "workspace/parent.txt", "content": "parent"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "root done", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	_, runID := sendPlan(t, e, root.ID, msg)
	run := waitRunEnded(t, e, runID, 20*time.Second)
	if run.Status != "completed" {
		events, _ := e.board.ListAgentEvents(root.ID, 0, 2000)
		var tail []string
		for _, ev := range events {
			tail = append(tail, ev.Type+":"+researchClip(ev.PayloadJSON, 300))
		}
		t.Fatalf("root run: %+v\nevents:\n%s", run, strings.Join(tail, "\n"))
	}
	children, _ := e.board.ListAgentChildren(root.ID)
	if len(children) != 1 {
		t.Fatalf("children: %+v", children)
	}
	childID := children[0].ID
	runs, _ := e.board.ListAgentToolRuns(childID, 100)
	readOK, ownOK, rootWriteFailed, own2OK := false, false, false, false
	for _, tr := range runs {
		switch tr.ToolName {
		case "Read":
			if tr.Status == "completed" && strings.Contains(tr.Output, "root secret material") {
				readOK = true
			}
		case "Write":
			if strings.Contains(tr.InputJSON, "own2.txt") && tr.Status == "completed" {
				own2OK = true
			} else if strings.Contains(tr.InputJSON, "workspace/own.txt") && tr.Status == "completed" {
				ownOK = true
			} else if strings.Contains(tr.InputJSON, "must fail") && tr.Status == "failed" && strings.Contains(tr.Output, "path escapes") {
				rootWriteFailed = true
			}
		}
	}
	if !readOK || !ownOK || !own2OK || !rootWriteFailed {
		t.Fatalf("ancestor isolation mismatch: read=%v own=%v own2=%v rootWriteRejected=%v runs=%+v", readOK, ownOK, own2OK, rootWriteFailed, runs)
	}
	if data, _ := os.ReadFile(absRootFile); string(data) != "root evidence" {
		t.Fatalf("child modified ancestor file: %q", string(data))
	}

	// Writeup child produces WRITEUP.md + exp.py via Write and reports artifacts.
	wuRoot, err := e.CreateSessionWithRole("writeup root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	wuTask := childTask("prepare writeup", t, []map[string]any{
		toolStep("Write", map[string]any{"file_path": "workspace/WRITEUP.md", "content": "# Writeup\n\nUnverified until confirmed.\n"}),
		toolStep("Write", map[string]any{"file_path": "workspace/exp.py", "content": "print('exp')\n"}),
		toolStep("report_outcome", map[string]any{
			"state": "partial", "summary": "writeup drafted", "criterion": "writeup and exp exist",
			"artifacts": []string{"workspace/WRITEUP.md", "workspace/exp.py"},
		}),
		textStep("writeup complete"),
	})
	wuMsg := planMessage(t, []map[string]any{
		toolStep("delegate_agent", map[string]any{"agent_key": "writeup", "task": wuTask}),
		toolStep("Write", map[string]any{"file_path": "workspace/root.txt", "content": "r"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "writeup delivered", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	_, wuRunID := sendPlan(t, e, wuRoot.ID, wuMsg)
	wuRun := waitRunEnded(t, e, wuRunID, 20*time.Second)
	if wuRun.Status != "completed" {
		events, _ := e.board.ListAgentEvents(wuRoot.ID, 0, 2000)
		var tail []string
		for _, ev := range events {
			tail = append(tail, ev.Type+":"+researchClip(ev.PayloadJSON, 300))
		}
		t.Fatalf("writeup root run: %+v\nevents:\n%s", wuRun, strings.Join(tail, "\n"))
	}
	wuChildren, _ := e.board.ListAgentChildren(wuRoot.ID)
	if len(wuChildren) != 1 || wuChildren[0].AgentKey != "writeup" {
		t.Fatalf("writeup children: %+v", wuChildren)
	}
	wuID := wuChildren[0].ID
	for _, rel := range []string{"workspace/WRITEUP.md", "workspace/exp.py"} {
		if info, err := os.Stat(filepath.Join(e.sessionDir(wuID), filepath.FromSlash(rel))); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("writeup artifact %s missing: %v", rel, err)
		}
	}
	latest, ok, _ := e.board.GetLatestAgentOutcome(wuID)
	if !ok || latest.State != "partial" || !strings.Contains(latest.ArtifactsJSON, "workspace/WRITEUP.md") {
		t.Fatalf("writeup outcome: %+v ok=%v", latest, ok)
	}
	wuEvents, _ := e.board.ListAgentEvents(wuID, 0, 2000)
	sawOutcomeEvent := false
	for _, ev := range wuEvents {
		if ev.Type == "outcome.updated" && strings.Contains(ev.PayloadJSON, `"state":"partial"`) {
			sawOutcomeEvent = true
		}
	}
	if !sawOutcomeEvent {
		t.Fatal("report_outcome did not emit outcome.updated")
	}
	// Parent file aggregation finds descendant writeup artifacts.
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/v1/agent/sessions/" + wuRoot.ID + "/files?include_children=1")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("files api: %v %v", resp, err)
	}
	var fileBody struct {
		Files []struct {
			Path      string `json:"path"`
			SessionID string `json:"session_id"`
		} `json:"files"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&fileBody)
	resp.Body.Close()
	foundWriteup := false
	for _, f := range fileBody.Files {
		if f.Path == "workspace/WRITEUP.md" && f.SessionID == wuID {
			foundWriteup = true
		}
	}
	if !foundWriteup {
		t.Fatalf("parent files API did not aggregate child writeup: %+v", fileBody.Files)
	}
}

func TestSharedBudgetAcrossTree(t *testing.T) {
	e := testEngine(t, func(c *Config) { c.CallBudget = 2 })
	root, err := e.CreateSessionWithRole("budget root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	child := childTask("budget child", t, []map[string]any{
		toolStep("Write", map[string]any{"file_path": "workspace/b.txt", "content": "b"}),
		textStep("done"),
	})
	msg := planMessage(t, []map[string]any{
		toolStep("Write", map[string]any{"file_path": "workspace/r.txt", "content": "r"}),
		toolStep("delegate_agents", map[string]any{"tasks": []map[string]any{{"agent_key": "solver", "task": child}}}),
		textStep("never"),
	})
	_, runID := sendPlan(t, e, root.ID, msg)
	run := waitRunEnded(t, e, runID, 15*time.Second)
	if run.Status != "budget_exhausted" || run.TerminalReason != "budget_exhausted" {
		t.Fatalf("root budget status: %+v", run)
	}
	wfRow, ok, _ := e.board.GetAgentWorkflowRun(root.ID)
	if !ok || wfRow.ModelCalls > 2 || wfRow.ModelCalls != 2 {
		t.Fatalf("shared budget row: %+v ok=%v", wfRow, ok)
	}
	children, _ := e.board.ListAgentChildren(root.ID)
	if len(children) != 1 {
		t.Fatalf("children: %+v", children)
	}
	childRun, _, _ := e.board.GetLatestAgentRun(children[0].ID)
	// The child shares the exhausted workflow budget. Depending on scheduling it
	// observes budget_exhausted directly or is drained/cancelled when the root
	// ends; either way it must never be reported as completed.
	if childRun.Status != "budget_exhausted" && childRun.Status != "cancelled" {
		t.Fatalf("child should share exhausted budget (or be drained as cancelled): %+v", childRun)
	}
	mem, _ := NewResearchMemory(e.sessionDir(root.ID))
	st, _ := mem.RunState()
	if st == nil || st.Status != "budget_exhausted" {
		t.Fatalf("research state after budget: %+v", st)
	}
	runs, _ := e.board.ListRunningAgentRuns()
	if len(runs) != 0 {
		t.Fatalf("orphan runs: %+v", runs)
	}
}

func TestInjectedClockDeadlineTimeout(t *testing.T) {
	var clockNanos atomic.Int64
	base := time.Now()
	clockNanos.Store(base.UnixNano())
	e := testEngine(t, func(c *Config) {
		c.Now = func() time.Time { return time.Unix(0, clockNanos.Load()) }
	})
	sess, err := e.CreateSessionWithRole("deadline", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	msg := planMessage(t, []map[string]any{
		toolStep("Shell", map[string]any{"command": "echo deadline-probe"}),
		textStep("done"),
	})
	_, runID := sendPlan(t, e, sess.ID, msg)
	app := pendingApprovalFor(t, e, sess.ID)
	// Simulate 5h passing (role budget is 4h) without waiting.
	clockNanos.Store(base.Add(5 * time.Hour).UnixNano())
	if _, err := e.DecideApproval(app.ID, "approve", "tester", "ok"); err != nil {
		t.Fatal(err)
	}
	run := waitRunEnded(t, e, runID, 10*time.Second)
	if run.Status != "timeout" || run.TerminalReason != "timeout" {
		t.Fatalf("deadline status: %+v", run)
	}
	mem, _ := NewResearchMemory(e.sessionDir(sess.ID))
	st, _ := mem.RunState()
	if st == nil || st.Status != "timeout" {
		t.Fatalf("research state after deadline: %+v", st)
	}
	events, _ := e.board.ListAgentEvents(sess.ID, 0, 2000)
	found := false
	for _, ev := range events {
		if ev.Type == "run.finished" && strings.Contains(ev.PayloadJSON, `"terminal_reason":"timeout"`) {
			found = true
		}
	}
	if !found {
		t.Fatal("missing timeout terminal event")
	}
}

func TestRestartMarksWorkflowAndDelegationInterrupted(t *testing.T) {
	e := testEngine(t, nil)
	sess, err := e.CreateSessionWithRole("restart", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	_ = e.board.UpsertAgentWorkflowRun(blackboard.AgentWorkflowRun{
		RootSessionID: sess.ID, State: "running", ModelCalls: 3, BudgetLimit: 200,
		DeadlineAt: time.Now().Add(time.Hour).Unix(), StartedAt: time.Now().Unix(),
	})
	child := createDirectChildSession(t, e, sess, "solver")
	if err := e.board.CreateAgentDelegation(blackboard.AgentDelegation{
		ChildSessionID: child.ID, ParentSessionID: sess.ID, RootSessionID: sess.ID,
		AgentKey: "solver", Task: "x", State: "running",
	}); err != nil {
		t.Fatal(err)
	}
	e2, err := NewEngine(e.cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	wfRow, ok, _ := e2.board.GetAgentWorkflowRun(sess.ID)
	if !ok || wfRow.State != "interrupted" || wfRow.FinishedAt == 0 {
		t.Fatalf("workflow not interrupted: %+v ok=%v", wfRow, ok)
	}
	d, ok, _ := e2.board.GetAgentDelegation(child.ID)
	if !ok || d.State != "interrupted" {
		t.Fatalf("delegation not interrupted: %+v ok=%v", d, ok)
	}
	// Interrupted runs are not replayed: no active run exists after restart.
	if e2.ActiveRunID(sess.ID) != "" || e2.ActiveRunID(child.ID) != "" {
		t.Fatal("restart replayed a run")
	}
}
