package state

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cobble/internal/blackboard"
	"cobble/internal/platform"
)

type staticSubmitter struct {
	result *platform.SubmitResult
	err    error
}

func (s staticSubmitter) SubmitFlag(context.Context, string, string) (*platform.SubmitResult, error) {
	return s.result, s.err
}

func TestSubmitGroundedWritesAcceptedSolutionNote(t *testing.T) {
	const pid = "65711f4e2b1c3d4e5f607182"
	workdir := t.TempDir()
	board := openSolutionNoteBoard(t, workdir)
	seedSolutionNoteChallenge(t, board, pid, "flag{ok}", true)

	m := &Machine{
		Board:     board,
		Submitter: staticSubmitter{result: &platform.SubmitResult{Score: 100}},
		Cfg:       MachineConfig{Workdir: workdir},
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	details := map[string]*platform.ChallengeDetail{
		pid: {PID: pid, Title: "Demo", EnableSubmitFlag: true},
	}
	if err := m.submitGrounded(context.Background(), details); err != nil {
		t.Fatalf("submitGrounded: %v", err)
	}

	path := solutionNotePath(workdir, pid)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read solution note: %v", err)
	}
	note := string(data)
	for _, want := range []string{
		"# 解题思路审计",
		"flag{ok}",
		"`accepted`",
		"`toolrun#",
		"artifact-demo",
		"candidate flag: flag{ok}",
	} {
		if !strings.Contains(note, want) {
			t.Fatalf("solution note missing %q:\n%s", want, note)
		}
	}
	accepted, err := board.HasAcceptedSubmission(pid)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted {
		t.Fatal("accepted submission was not persisted")
	}
}

func TestSubmitGroundedAsyncAuditDoesNotBlockSubmission(t *testing.T) {
	const pid = "65711f4e2b1c3d4e5f607184"
	workdir := t.TempDir()
	board := openSolutionNoteBoard(t, workdir)
	seedSolutionNoteChallenge(t, board, pid, "flag{async}", true)
	m := &Machine{
		Board:     board,
		Submitter: staticSubmitter{result: &platform.SubmitResult{Score: 100}},
		Cfg:       MachineConfig{Workdir: workdir, AsyncAudit: true},
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	details := map[string]*platform.ChallengeDetail{pid: {PID: pid, Title: "Demo", EnableSubmitFlag: true}}
	if err := m.submitGrounded(context.Background(), details); err != nil {
		t.Fatalf("submitGrounded: %v", err)
	}
	m.auditWG.Wait()
	if _, err := os.Stat(solutionNotePath(workdir, pid)); err != nil {
		t.Fatalf("async audit note missing: %v", err)
	}
}

func TestSubmitGroundedWritesRejectedSolutionNote(t *testing.T) {
	const pid = "65711f4e2b1c3d4e5f607183"
	workdir := t.TempDir()
	board := openSolutionNoteBoard(t, workdir)
	seedSolutionNoteChallenge(t, board, pid, "flag{wrong}", false)

	m := &Machine{
		Board: board,
		Submitter: staticSubmitter{err: &platform.APIError{
			ErrCode: "wrong_flag",
			Msg:     "flag rejected",
		}},
		Cfg:    MachineConfig{Workdir: workdir},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	details := map[string]*platform.ChallengeDetail{
		pid: {PID: pid, Title: "Demo", EnableSubmitFlag: true},
	}
	if err := m.submitGrounded(context.Background(), details); err != nil {
		t.Fatalf("submitGrounded: %v", err)
	}

	data, err := os.ReadFile(solutionNotePath(workdir, pid))
	if err != nil {
		t.Fatalf("read solution note: %v", err)
	}
	note := string(data)
	for _, want := range []string{"flag{wrong}", "`rejected`", "平台拒绝了候选 flag"} {
		if !strings.Contains(note, want) {
			t.Fatalf("solution note missing %q:\n%s", want, note)
		}
	}
}

func TestFetchRoundWritesSolutionNoteForPlatformSolvedChallenge(t *testing.T) {
	const pid = "65711f4e2b1c3d4e5f607182"
	workdir := t.TempDir()
	board := openSolutionNoteBoard(t, workdir)
	m := &Machine{
		Platform: solvedPlatform{},
		Board:    board,
		Cfg:      MachineConfig{Workdir: workdir},
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	inputs, _, err := m.fetchRound(context.Background())
	if err != nil {
		t.Fatalf("fetchRound: %v", err)
	}
	if !inputs[pid].AlreadySolved {
		t.Fatalf("challenge was not marked already solved: %+v", inputs[pid])
	}

	data, err := os.ReadFile(solutionNotePath(workdir, pid))
	if err != nil {
		t.Fatalf("read solution note: %v", err)
	}
	note := string(data)
	for _, want := range []string{
		"平台同步状态: `already solved`",
		"platform reports challenge already solved",
		"本轮没有向平台重新提交候选 flag",
	} {
		if !strings.Contains(note, want) {
			t.Fatalf("solution note missing %q:\n%s", want, note)
		}
	}
}

func TestCandidateEvidenceRejectsCircularScriptOutput(t *testing.T) {
	workdir := t.TempDir()
	board := openSolutionNoteBoard(t, workdir)
	pid := "65711f4e2b1c3d4e5f607184"
	if err := board.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "Demo"}); err != nil {
		t.Fatal(err)
	}
	intentID, err := board.AddChallengeIntent(pid, "reason", "run_tool",
		`{"tool":"python_script","params":{"code":"print('Ly_Flag{guess}')"}}`, "circular")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := board.ClaimPending(); err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if err := board.FinishIntent(intentID, `{}`); err != nil {
		t.Fatal(err)
	}
	if _, err := board.AddArtifact(blackboard.Artifact{
		ArtifactID: "artifact-circular", ChallengeID: pid, IntentID: intentID,
		Kind: "tool_stdout", Path: "data/tool-logs/circular.stdout",
	}); err != nil {
		t.Fatal(err)
	}
	factID, err := board.AddFactReturningID(pid, "candidate flag: Ly_Flag{guess}", "model", 0.9)
	if err != nil {
		t.Fatal(err)
	}
	if err := board.LinkFactToArtifacts(pid, factID, intentID); err != nil {
		t.Fatal(err)
	}
	m := &Machine{Board: board}
	circular, err := m.candidateEvidenceCircular(pid, candidateFlag{ID: factID, Flag: "Ly_Flag{guess}"})
	if err != nil {
		t.Fatal(err)
	}
	if !circular {
		t.Fatal("hardcoded script output was not marked as circular evidence")
	}
}

func TestCandidatesPreferDuplicateWithEvidence(t *testing.T) {
	workdir := t.TempDir()
	board := openSolutionNoteBoard(t, workdir)
	pid := "65711f4e2b1c3d4e5f607185"
	if err := board.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "Demo"}); err != nil {
		t.Fatal(err)
	}
	intentID, err := board.AddChallengeIntent(pid, "reason", "run_tool",
		`{"tool":"python_script","params":{"code":"derive()"}}`, "derive")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := board.ClaimPending(); err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if err := board.FinishIntent(intentID, `{}`); err != nil {
		t.Fatal(err)
	}
	if _, err := board.AddArtifact(blackboard.Artifact{
		ArtifactID: "artifact-derived", ChallengeID: pid, IntentID: intentID,
		Kind: "tool_stdout", Path: "data/tool-logs/derived.stdout",
	}); err != nil {
		t.Fatal(err)
	}
	first, err := board.AddFactReturningID(pid, "candidate flag: Ly_Flag{correct}", "model", 0.9)
	if err != nil {
		t.Fatal(err)
	}
	second, err := board.AddFactReturningID(pid, "candidate flag: Ly_Flag{correct}", "model", 0.9)
	if err != nil {
		t.Fatal(err)
	}
	if err := board.LinkFactToArtifacts(pid, second, intentID); err != nil {
		t.Fatal(err)
	}
	m := &Machine{Board: board}
	candidates := m.candidates([]blackboard.Fact{
		{ID: first, Content: "candidate flag: Ly_Flag{correct}"},
		{ID: second, Content: "candidate flag: Ly_Flag{correct}"},
	})
	if len(candidates) != 1 || candidates[0].ID != second {
		t.Fatalf("candidate did not prefer evidenced duplicate: %+v", candidates)
	}
}

func openSolutionNoteBoard(t *testing.T, workdir string) *blackboard.Blackboard {
	t.Helper()
	board, err := blackboard.Open(filepath.Join(workdir, "cobble.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { board.Close() })
	return board
}

func seedSolutionNoteChallenge(t *testing.T, board *blackboard.Blackboard, pid, flag string, withArtifact bool) {
	t.Helper()
	if err := board.UpsertChallenge(blackboard.Challenge{
		PID: pid, Title: "Demo", Type: "reverse", Score: 100,
	}); err != nil {
		t.Fatal(err)
	}

	intentID, err := board.AddChallengeIntent(pid, "explore", "run_tool",
		`{"tool":"file","params":{"path":"data/`+pid+`/demo.bin"}}`, "identify the artifact type")
	if err != nil {
		t.Fatal(err)
	}
	running, ok, err := board.ClaimPending()
	if err != nil {
		t.Fatal(err)
	}
	if !ok || running.ID != intentID {
		t.Fatalf("claim pending intent: ok=%v id=%d want=%d", ok, running.ID, intentID)
	}
	if err := board.FinishIntent(intentID, `{"stdout_path":"`+filepath.Join(workdirForIntent(pid), "stdout")+`"}`); err != nil {
		t.Fatal(err)
	}
	if err := board.RecordToolRun(blackboard.ToolRun{
		ChallengeID: pid, IntentID: intentID, Tool: "file",
		ExitCode: 0, StdoutBytes: 128, DurationMS: 12,
	}); err != nil {
		t.Fatal(err)
	}

	factID, err := board.AddFactReturningID(pid, "candidate flag: "+flag, "model", 0.9)
	if err != nil {
		t.Fatal(err)
	}
	if withArtifact {
		artifactID := "artifact-demo"
		if _, err := board.AddArtifact(blackboard.Artifact{
			ArtifactID: artifactID, ChallengeID: pid, IntentID: intentID,
			Kind: "tool_stdout", Path: "data/" + pid + "/demo.bin", SHA256: "abc123", Bytes: 128,
		}); err != nil {
			t.Fatal(err)
		}
		if err := board.AddArtifactChunk(blackboard.ArtifactChunk{
			ArtifactID: artifactID, ChallengeID: pid, Ordinal: 0,
			StartOffset: 0, EndOffset: len(flag), Text: "raw evidence contains " + flag, Tags: "flag",
		}); err != nil {
			t.Fatal(err)
		}
		if err := board.LinkFactToMatchingArtifacts(pid, factID, flag); err != nil {
			t.Fatal(err)
		}
	}
}

func workdirForIntent(pid string) string {
	return filepath.Join("var", "data", "tool-logs", pid)
}
