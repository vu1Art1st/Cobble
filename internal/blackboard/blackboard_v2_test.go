package blackboard

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChallengeFactIntentLifecycle(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()

	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "rev1", Type: "reverse", Score: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, "identify"); err != nil {
		t.Fatal(err)
	}
	if err := b.AddFact(pid, "ELF64 binary", "intent#1", 0.8); err != nil {
		t.Fatal(err)
	}

	intents, err := b.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 || intents[0].ChallengeID != pid || intents[0].Direction != "explore" {
		t.Fatalf("unexpected intent: %+v", intents[0])
	}
	facts, err := b.ListFacts(pid, 10)
	if err != nil || len(facts) == 0 {
		t.Fatalf("facts=%+v err=%v", facts, err)
	}
	found := false
	for _, f := range facts {
		if f.Content == "ELF64 binary" {
			found = true
		}
	}
	if !found {
		t.Fatalf("ELF64 fact missing: %+v", facts)
	}

	if err := b.MarkChallenge(pid, "abandoned", "token budget exhausted"); err != nil {
		t.Fatal(err)
	}
	if err := b.AbandonChallengeIntents(pid, "challenge abandoned"); err != nil {
		t.Fatal(err)
	}
	abandoned, _ := b.ListChallengesByStatus("abandoned")
	if len(abandoned) != 1 || !strings.Contains(abandoned[0].AbandonReason, "budget") {
		t.Fatalf("abandoned=%+v", abandoned)
	}
	intents, _ = b.ListIntents()
	if intents[0].Status != "abandoned" {
		t.Fatalf("intent status=%s", intents[0].Status)
	}

	if err := b.RecordToolRun(ToolRun{ChallengeID: pid, IntentID: intents[0].ID, Tool: "file", ExitCode: 0, StdoutBytes: 100, DurationMS: 12}); err != nil {
		t.Fatal(err)
	}
}

func TestExpireRoundStopsPendingIntents(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.AddIntent("boom", "{}")
	b.AddIntent("echo", "{}")
	if err := b.ExpireRound(); err != nil {
		t.Fatal(err)
	}
	intents, _ := b.ListIntents()
	for _, it := range intents {
		if it.Status != "expired" {
			t.Fatalf("intent %d status=%s want expired", it.ID, it.Status)
		}
	}
}

func TestRecoverRunningIntents(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "recover.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	first, err := b.AddIntent("run_tool", `{"tool":"file"}`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, ok, err := b.ClaimPending(); err != nil || !ok {
			t.Fatalf("claim first %d: ok=%v err=%v", i, ok, err)
		}
		if i < 2 {
			if err := b.RequeueIntent(first); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := b.AddIntent("run_tool", `{"tool":"strings"}`); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := b.ClaimPending(); err != nil || !ok {
		t.Fatalf("claim second: ok=%v err=%v", ok, err)
	}

	requeued, failed, err := b.RecoverRunningIntents(3)
	if err != nil {
		t.Fatal(err)
	}
	if requeued != 1 || failed != 1 {
		t.Fatalf("requeued=%d failed=%d", requeued, failed)
	}
	intents, err := b.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if intents[0].Status != "failed" || intents[1].Status != "pending" {
		t.Fatalf("unexpected statuses: %+v", intents)
	}
}

func TestSelfHealIncidentDedup(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "incident.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	inc := SelfHealIncident{
		RoundID: "round-1", Kind: "worker_error", Signature: "sig",
		Status: "open", Trigger: "failed", ContextJSON: "{}",
	}
	first, duplicate, err := b.UpsertSelfHealIncident(inc, 10*time.Minute)
	if err != nil || duplicate {
		t.Fatalf("insert id=%d duplicate=%v err=%v", first, duplicate, err)
	}
	second, duplicate, err := b.UpsertSelfHealIncident(inc, 10*time.Minute)
	if err != nil || !duplicate || second != first {
		t.Fatalf("dedup id=%d duplicate=%v err=%v", second, duplicate, err)
	}
}

func TestClaimSkipsStaleChallengeGeneration(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "generation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.Exec(`UPDATE challenges SET generation=2 WHERE pid=?`, pid); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := b.ClaimPending(); err != nil || ok {
		t.Fatalf("stale generation claimed: ok=%v err=%v", ok, err)
	}
	if _, err := b.AddChallengeIntentGeneration(pid, 2, "explore", "run_tool", `{"tool":"file"}`, ""); err != nil {
		t.Fatal(err)
	}
	it, ok, err := b.ClaimPending()
	if err != nil || !ok || it.Generation != 2 {
		t.Fatalf("current generation not claimable: ok=%v it=%+v err=%v", ok, it, err)
	}
}

func TestAbandonRunningIntentPreventsResultWriteback(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "abandon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, ""); err != nil {
		t.Fatal(err)
	}
	it, ok, err := b.ClaimPending()
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if err := b.MarkChallenge(pid, "abandoned", "test"); err != nil {
		t.Fatal(err)
	}
	if err := b.AbandonChallengeIntents(pid, "challenge abandoned"); err != nil {
		t.Fatal(err)
	}
	if err := b.FinishIntent(it.ID, `{"ok":true}`); !errors.Is(err, ErrIntentNotRunning) {
		t.Fatalf("want ErrIntentNotRunning, got %v", err)
	}
	intents, _ := b.ListIntents()
	if intents[0].Status != "abandoned" || intents[0].Result != "" {
		t.Fatalf("abandoned intent was overwritten: %+v", intents[0])
	}
}

func TestSubmissionLedgerClassifiesOutcomes(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "submissions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	id, err := b.AddSubmission("p1", "flag{x}")
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := b.ListSubmissions("p1", 10)
	if len(rows) != 1 || rows[0].Status != "unknown" {
		t.Fatalf("initial ledger status: %+v", rows)
	}
	if err := b.UpdateSubmission(id, "accepted", 0); err != nil {
		t.Fatal(err)
	}
	accepted, err := b.HasAcceptedSubmission("p1")
	if err != nil || !accepted {
		t.Fatalf("zero-score accepted not recognized: accepted=%v err=%v", accepted, err)
	}
	if err := b.UpdateSubmission(id, "submitted", 0); err == nil {
		t.Fatal("invalid submission status accepted")
	}
}

func TestSubmissionDedupOnlyUsesDefinitiveOutcomes(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "submissions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	id, err := b.AddSubmission("p1", "flag{retry}")
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"unknown", "error"} {
		if err := b.UpdateSubmission(id, status, 0); err != nil {
			t.Fatal(err)
		}
		tried, err := b.WasFlagSubmitted("p1", "flag{retry}")
		if err != nil || tried {
			t.Fatalf("status=%s tried=%v err=%v; unknown/error must stay retryable", status, tried, err)
		}
	}
	if err := b.UpdateSubmission(id, "rejected", 0); err != nil {
		t.Fatal(err)
	}
	tried, err := b.WasFlagSubmitted("p1", "flag{retry}")
	if err != nil || !tried {
		t.Fatalf("rejected flag should be deduplicated: tried=%v err=%v", tried, err)
	}
}

func TestChallengeStatusTransitions(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "transitions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := b.MarkChallenge(pid, "bootstrap_failed", "model error"); err != nil {
		t.Fatal(err)
	}
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	c, ok, err := b.GetChallenge(pid)
	if err != nil || !ok || c.Status != "active" {
		t.Fatalf("recoverable failure did not reactivate: ok=%v challenge=%+v err=%v", ok, c, err)
	}
	if err := b.MarkChallenge(pid, "solved", ""); err != nil {
		t.Fatal(err)
	}
	if err := b.MarkChallenge(pid, "abandoned", "late"); err == nil {
		t.Fatal("solved challenge regressed to abandoned")
	}
	if err := b.MarkChallenge(pid, "invalid", ""); err == nil {
		t.Fatal("invalid challenge status accepted")
	}
}

func TestIntentDAGWaitsForDependencyAndSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dag.db")
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	first, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.AddChallengeIntentDAG(pid, 1, "reason", "read_evidence", `{"query":"flag"}`, "", []int64{first})
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := b.ClaimPendingWithLease("worker-a", time.Minute)
	if err != nil || !ok || claimed.ID != first || claimed.LeaseOwner != "worker-a" || claimed.LeaseUntil == 0 {
		t.Fatalf("first claim: ok=%v it=%+v err=%v", ok, claimed, err)
	}
	if _, ok, err := b.ClaimPending(); err != nil || ok {
		t.Fatalf("dependent claimed before dependency completed: ok=%v err=%v", ok, err)
	}
	if err := b.FinishIntent(first, `{"ok":true}`); err != nil {
		t.Fatal(err)
	}
	b.Close()

	b, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	claimed, ok, err = b.ClaimPending()
	if err != nil || !ok || claimed.ID != second || len(claimed.DependsOn) != 1 || claimed.DependsOn[0] != first {
		t.Fatalf("dependent claim after restart: ok=%v it=%+v err=%v", ok, claimed, err)
	}
}

func TestFailedDependencyBlocksDownstreamIntents(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "blocked.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	first, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.AddChallengeIntentDAG(pid, 1, "reason", "read_evidence", `{"query":"x"}`, "", []int64{first})
	if err != nil {
		t.Fatal(err)
	}
	third, err := b.AddChallengeIntentDAG(pid, 1, "reason", "read_evidence", `{"query":"y"}`, "", []int64{second})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := b.ClaimPending(); err != nil || !ok {
		t.Fatalf("claim first: ok=%v err=%v", ok, err)
	}
	if err := b.FailIntent(first, "boom"); err != nil {
		t.Fatal(err)
	}
	intents, err := b.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if intents[1].Status != "blocked" || intents[2].Status != "blocked" {
		t.Fatalf("dependents not blocked: %+v", intents)
	}
	if intents[1].ID != second || intents[2].ID != third {
		t.Fatalf("unexpected intent ids: %+v", intents)
	}
}

func TestEvidenceGraphLinksFactToRawChunk(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "evidence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if _, err := b.AddArtifact(Artifact{
		ArtifactID: "artifact-1", ChallengeID: pid, IntentID: 7, Kind: "tool_stdout",
		Path: "data/tool-logs/1.stdout", SHA256: "abc", Bytes: 64,
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.AddArtifactChunk(ArtifactChunk{
		ArtifactID: "artifact-1", ChallengeID: pid, Ordinal: 0,
		StartOffset: 0, EndOffset: 32, Text: "found flag{demo} in output",
	}); err != nil {
		t.Fatal(err)
	}
	factID, err := b.AddFactReturningID(pid, "candidate flag: flag{demo}", "model", 0.9)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.LinkFactToMatchingArtifacts(pid, factID, "flag{demo}"); err != nil {
		t.Fatal(err)
	}
	linked, err := b.FactHasEvidence(factID)
	if err != nil || !linked {
		t.Fatalf("fact not linked: linked=%v err=%v", linked, err)
	}
	edges, err := b.ListEvidenceEdges(pid, factID, 10)
	if err != nil || len(edges) != 1 || edges[0].ArtifactID != "artifact-1" || edges[0].ChunkID == 0 {
		t.Fatalf("unexpected edges: %+v err=%v", edges, err)
	}
	if edges[0].StartOffset != 6 || edges[0].EndOffset != 16 {
		t.Fatalf("unexpected match offsets: %+v", edges[0])
	}
}

func TestEvidenceGraphCopiesEdgesFromSupportingToolFact(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "evidence-copy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if _, err := b.AddArtifact(Artifact{
		ArtifactID: "artifact-tool", ChallengeID: pid, IntentID: 3, Kind: "tool_stdout",
		Path: "data/tool-logs/3.stdout", SHA256: "def", Bytes: 128,
	}); err != nil {
		t.Fatal(err)
	}
	toolFact, err := b.AddFactReturningID(pid, "tool python_script decoded flag-like strings: flag{derived}", "intent#3", 0.7)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.LinkFactToArtifacts(pid, toolFact, 3); err != nil {
		t.Fatal(err)
	}
	candidateFact, err := b.AddFactReturningID(pid, "candidate flag: flag{derived}", "model", 0.9)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.LinkFactToSupportingFacts(pid, candidateFact, []string{"flag{derived}"}); err != nil {
		t.Fatal(err)
	}
	linked, err := b.FactHasEvidence(candidateFact)
	if err != nil || !linked {
		t.Fatalf("candidate fact did not inherit evidence: linked=%v err=%v", linked, err)
	}
	edges, err := b.ListEvidenceEdges(pid, candidateFact, 10)
	if err != nil || len(edges) != 1 || edges[0].ArtifactID != "artifact-tool" {
		t.Fatalf("unexpected inherited edges: %+v err=%v", edges, err)
	}
}

func TestRenewIntentLeaseExtendsOwnedRunningIntent(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "lease.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	id, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := b.ClaimPendingWithLease("worker-a", time.Minute)
	if err != nil || !ok || claimed.ID != id {
		t.Fatalf("claim: ok=%v intent=%+v err=%v", ok, claimed, err)
	}
	if err := b.RenewIntentLease(id, "worker-a", 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	intents, err := b.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 || intents[0].LeaseUntil <= claimed.LeaseUntil {
		t.Fatalf("lease was not extended: before=%d after=%+v", claimed.LeaseUntil, intents)
	}
	if err := b.RenewIntentLease(id, "worker-b", time.Minute); err == nil {
		t.Fatal("non-owner lease renewal should fail")
	}
}
