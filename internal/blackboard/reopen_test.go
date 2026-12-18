package blackboard

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestReopenRequiresReasonAndKeepsMarkChallengeStrict(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "reopen-mark.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "pid-reopen-strict"
	seedGraphChallenge(t, b, "chal_reopen", pid)
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "runtime", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	if err := b.MarkChallenge(pid, "solved", "done"); err != nil {
		t.Fatal(err)
	}
	if err := b.MarkChallenge(pid, "active", "try again"); err == nil {
		t.Fatal("ordinary solved -> active transition must stay rejected")
	}
	if _, err := b.ReopenChallenge("chal_reopen", "  ", "operator"); !errors.Is(err, ErrReopenReasonRequired) {
		t.Fatalf("empty reason accepted: %v", err)
	}
	if _, err := b.ReopenChallenge("chal_reopen", "new external input", "bad source"); !errors.Is(err, ErrReopenSourceInvalid) {
		t.Fatalf("invalid source accepted: %v", err)
	}
}

func TestReopenAppendsFeedbackFactAndIsIdempotent(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "reopen.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "pid-reopen-1"
	seedGraphChallenge(t, b, "chal_reopen", pid)
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "runtime", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	oldFact, err := b.AddFactReturningID(pid, "original conclusion", "intent#1", 0.9)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddSubmission(pid, "flag{old}"); err != nil {
		t.Fatal(err)
	}
	if err := b.MarkChallenge(pid, "solved", "done"); err != nil {
		t.Fatal(err)
	}
	if err := b.updateWorkbenchChallengeStatusForTest("chal_reopen", "solved"); err != nil {
		t.Fatal(err)
	}
	outcome, err := b.ReopenChallenge("chal_reopen", "new external telemetry", "operator")
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Reopened || outcome.FeedbackFactID == 0 || outcome.Status != "active" {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
	if !strings.Contains(outcome.FeedbackFactBody, "new external telemetry") ||
		!strings.Contains(outcome.FeedbackFactBody, "source=operator") ||
		outcome.FeedbackFactSource != "reopen:operator" {
		t.Fatalf("feedback fact is not traceable: %+v", outcome)
	}
	runtime, found, err := b.GetChallenge(pid)
	if err != nil || !found || runtime.Status != "active" {
		t.Fatalf("runtime challenge was not reopened: %+v found=%v err=%v", runtime, found, err)
	}
	challenge, found, err := b.GetWorkbenchChallenge("chal_reopen")
	if err != nil || !found || challenge.Status != "active" || challenge.Revision != 2 {
		t.Fatalf("workbench challenge was not reopened: %+v found=%v err=%v", challenge, found, err)
	}
	facts, err := b.ListFacts(pid, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 || facts[0].ID != oldFact || facts[0].Content != "original conclusion" {
		t.Fatalf("old fact must be preserved and new fact appended: %+v", facts)
	}
	submissions, err := b.ListSubmissions(pid, 10)
	if err != nil || len(submissions) != 1 || submissions[0].Flag != "flag{old}" {
		t.Fatalf("old submission must be preserved: %+v err=%v", submissions, err)
	}
	// The reopen fact is a real graph fact, readable in the projection.
	snapshot, err := b.GraphSnapshot("chal_reopen")
	if err != nil {
		t.Fatal(err)
	}
	foundFact := false
	for _, node := range snapshot.Nodes {
		if node.Kind == "fact" && node.Content == outcome.FeedbackFactBody {
			foundFact = true
		}
	}
	if !foundFact {
		t.Fatalf("feedback fact not readable from graph: %+v", snapshot.Nodes)
	}

	second, err := b.ReopenChallenge("chal_reopen", "new external telemetry", "operator")
	if err != nil {
		t.Fatal(err)
	}
	if second.Reopened || second.FeedbackFactID != outcome.FeedbackFactID {
		t.Fatalf("repeat reopen must be idempotent: first=%+v second=%+v", outcome, second)
	}
	after, err := b.ListFacts(pid, 100)
	if err != nil || len(after) != 2 {
		t.Fatalf("repeat reopen appended a duplicate fact: %+v err=%v", after, err)
	}
}

func TestReopenRejectsArchivedUnknownAndPlainActive(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "reopen-errors.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	seedGraphChallenge(t, b, "chal_open", "")
	if _, err := b.ReopenChallenge("chal_open", "reason", "operator"); !errors.Is(err, ErrChallengeNotSolved) {
		t.Fatalf("plain active challenge reopened: %v", err)
	}
	if err := b.updateWorkbenchChallengeStatusForTest("chal_open", "archived"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ReopenChallenge("chal_open", "reason", "operator"); !errors.Is(err, ErrChallengeArchived) {
		t.Fatalf("archived challenge reopened: %v", err)
	}
	if _, err := b.ReopenChallenge("chal_missing", "reason", "operator"); !errors.Is(err, ErrChallengeUnknown) {
		t.Fatalf("unknown challenge accepted: %v", err)
	}
}

func TestReopenWorksForRuntimeOnlyChallenge(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "reopen-runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "pid-runtime-only"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "runtime", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	if err := b.MarkChallenge(pid, "solved", "done"); err != nil {
		t.Fatal(err)
	}
	outcome, err := b.ReopenChallenge(pid, "operator noticed mismatch", "operator")
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Reopened || outcome.Status != "active" {
		t.Fatalf("unexpected runtime-only outcome: %+v", outcome)
	}
	runtime, _, _ := b.GetChallenge(pid)
	if runtime.Status != "active" {
		t.Fatalf("runtime challenge not reopened: %+v", runtime)
	}
	again, err := b.ReopenChallenge(pid, "operator noticed mismatch", "operator")
	if err != nil || again.Reopened || again.FeedbackFactID != outcome.FeedbackFactID {
		t.Fatalf("runtime-only repeat not idempotent: %+v err=%v", again, err)
	}
}

func (b *Blackboard) updateWorkbenchChallengeStatusForTest(id, status string) error {
	_, err := b.db.Exec(`UPDATE workbench_challenges SET status=? WHERE id=?`, status, id)
	return err
}
