package state

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/harness"
	"cobble/internal/platform"
	"cobble/internal/worker"
)

// ReplayProvider reruns one deterministic derivation in an isolated worker.
type ReplayProvider interface {
	Run(ctx context.Context, opts worker.Options, intent blackboard.Intent) worker.RunResult
}

type workerReplayProvider struct{}

func (workerReplayProvider) Run(ctx context.Context, opts worker.Options, intent blackboard.Intent) worker.RunResult {
	return worker.Run(ctx, opts, intent)
}

// GroundingDeps is the narrow dependency set the candidate-grounding decision
// needs. The round machine and the Workbench write path both build one, so a
// candidate is grounded by exactly one implementation: the round machine's.
type GroundingDeps struct {
	Board         *blackboard.Blackboard
	Replay        ReplayProvider
	Exec          *worker.Executor
	ReplayMode    string
	ReplayTimeout time.Duration
	Session       *harness.SessionLog
}

func (d GroundingDeps) provider() ReplayProvider {
	if d.Replay != nil {
		return d.Replay
	}
	return workerReplayProvider{}
}

// GroundingVerdict is the outcome of one grounding decision. Detail is written
// to the ledger so an operator can read why a candidate is or is not grounded.
type GroundingVerdict struct {
	Grounded bool
	Status   string
	Mode     string
	Detail   string
}

// GroundStoredCandidate grounds one flag_candidates row created outside the
// round machine (the Workbench write path).
//
// The candidate's source_fact_id is its evidence fact, which is exactly the
// identity the round machine passes to verifyCandidateEvidence, so the evidence
// edges and replay derivations are read the same way. Only the lookup of the
// candidate row differs.
func (d GroundingDeps) GroundStoredCandidate(ctx context.Context, challengeID string, candidateID int64) (GroundingVerdict, error) {
	if d.Board == nil {
		return GroundingVerdict{}, fmt.Errorf("grounding: no blackboard configured")
	}
	record, ok, err := d.Board.GetFlagCandidateByID(candidateID)
	if err != nil {
		return GroundingVerdict{}, err
	}
	if !ok {
		return GroundingVerdict{}, fmt.Errorf("grounding: flag candidate %d does not exist", candidateID)
	}
	if record.ChallengeID != challengeID {
		return GroundingVerdict{}, fmt.Errorf("grounding: flag candidate %d belongs to challenge %q", candidateID, record.ChallengeID)
	}
	return d.verifyCandidateEvidence(ctx, challengeID, candidateFlag{ID: record.SourceFactID, Flag: record.Flag})
}

// verifyCandidateEvidence is the inexpensive fast path first:
//  1. direct literal from a non-script tool/output => verified without replay;
//  2. derived literal from python_script => bounded replay with cache;
//  3. replay mode off => keep the existing literal gate behavior.
func (d GroundingDeps) verifyCandidateEvidence(ctx context.Context, pid string, candidate candidateFlag) (GroundingVerdict, error) {
	record, ok, err := d.Board.GetFlagCandidate(pid, candidate.Flag)
	if err != nil {
		return GroundingVerdict{}, err
	}
	lookupID := candidate.ID
	if record.ID > 0 {
		lookupID = record.ID
	}
	derivations, err := d.Board.ListFlagDerivationsByCandidate(lookupID, 100)
	if err != nil {
		return GroundingVerdict{}, err
	}
	if !ok && len(derivations) == 0 {
		derivations, err = d.Board.ListFlagDerivationsByCandidate(candidate.ID, 100)
		if err != nil {
			return GroundingVerdict{}, err
		}
	}
	for _, derivation := range derivations {
		if derivation.Mode == "direct_literal" && derivation.Status != "failed" {
			if record.ID > 0 {
				_ = d.Board.SetFlagCandidateStatus(record.ID, "grounded_direct", true)
			}
			return GroundingVerdict{
				Grounded: true, Status: "grounded_direct", Mode: "direct_literal",
				Detail: "a direct literal derivation is recorded for this candidate",
			}, nil
		}
	}
	// Legacy candidates may predate derivation rows. Load the edge/tool graph
	// only when the fast direct-derivation path did not already succeed.
	edges, err := d.Board.ListEvidenceEdges(pid, candidate.ID, 50)
	if err != nil {
		return GroundingVerdict{}, err
	}
	intents, err := d.Board.ListIntents()
	if err != nil {
		return GroundingVerdict{}, err
	}
	payloadByIntent := make(map[int64]string, len(intents))
	for _, it := range intents {
		payloadByIntent[it.ID] = it.Payload
	}

	// Reconstruct a direct verification from the persisted evidence edge and
	// source tool for candidates created before derivation rows existed.
	for _, edge := range edges {
		artifact, err := d.Board.GetArtifact(edge.ArtifactID)
		if err != nil {
			continue
		}
		tool := payloadToolName(payloadByIntent[artifact.IntentID])
		if tool != "python_script" {
			if record.ID > 0 {
				_ = d.Board.SetFlagCandidateStatus(record.ID, "grounded_direct", true)
			}
			return GroundingVerdict{
				Grounded: true, Status: "grounded_direct", Mode: "direct_literal",
				Detail: "the candidate's evidence edge comes from a direct (non-script) tool",
			}, nil
		}
	}

	mode := strings.ToLower(strings.TrimSpace(d.ReplayMode))
	if mode == "" {
		mode = "fallback"
	}
	if mode == "off" {
		return GroundingVerdict{
			Grounded: true, Mode: "literal_gate",
			Detail: "flag replay is disabled (mode=off); the literal gate decided",
		}, nil
	}
	for _, derivation := range derivations {
		if derivation.Mode != "derived_script" || derivation.Status == "failed" {
			continue
		}
		ok, err := d.replayDerivedScript(ctx, pid, candidate, derivation)
		if err != nil {
			return GroundingVerdict{}, err
		}
		if ok {
			if record.ID > 0 {
				_ = d.Board.SetFlagCandidateStatus(record.ID, "verified_replay", true)
			}
			return GroundingVerdict{
				Grounded: true, Status: "verified_replay", Mode: "derived_script",
				Detail: "a bounded replay reproduced the candidate from its source intent",
			}, nil
		}
	}
	if mode == "strict" {
		return GroundingVerdict{}, fmt.Errorf("candidate has no replayable derivation")
	}
	// fallback mode preserves the current literal gate when replay metadata is
	// unavailable, but never bypasses GateWithPolicy or circular evidence checks.
	return GroundingVerdict{
		Grounded: true, Mode: "literal_gate",
		Detail: "fallback mode: no replayable derivation, the literal gate decided",
	}, nil
}

func (d GroundingDeps) replayDerivedScript(ctx context.Context, pid string, candidate candidateFlag, derivation blackboard.FlagDerivation) (bool, error) {
	if d.Exec == nil {
		return false, fmt.Errorf("replay: worker executor is not configured")
	}
	intents, err := d.Board.ListIntents()
	if err != nil {
		return false, err
	}
	var source blackboard.Intent
	found := false
	for _, it := range intents {
		if it.ID == derivation.IntentID {
			source = it
			found = true
			break
		}
	}
	if !found || payloadToolName(source.Payload) != "python_script" {
		return false, nil
	}
	body := candidateBody(candidate.Flag)
	if strings.Contains(source.Payload, candidate.Flag) || (body != "" && strings.Contains(source.Payload, body)) {
		_, _ = d.Board.AddFlagDerivation(blackboard.FlagDerivation{
			ChallengeID: pid, CandidateID: derivation.CandidateID, FactID: derivation.FactID,
			IntentID: derivation.IntentID, ArtifactID: derivation.ArtifactID, Mode: "derived_script",
			ScriptSHA256: derivation.ScriptSHA256, InputSHA256: derivation.InputSHA256, OutputSHA256: derivation.OutputSHA256,
			Status: "failed", Detail: "circular: script payload contains candidate literal",
		})
		return false, nil
	}
	scriptHash := stableHash(source.Payload)
	inputHash := derivation.InputSHA256
	outputHash := stableHash(candidate.Flag)
	cached, err := d.Board.FindVerifiedDerivation(pid, scriptHash, inputHash, outputHash)
	if err != nil {
		return false, err
	}
	if cached {
		return true, nil
	}
	timeout := d.ReplayTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	opts := worker.Options{
		Self: d.Exec.Opts.Self, Script: d.Exec.Opts.Script, Interpreter: d.Exec.Opts.Interpreter,
		MemLimitMB: d.Exec.Opts.DefaultMemMB, CPULimitSec: d.Exec.Opts.DefaultCPUSec,
		Timeout: timeout, MaxOutputBytes: 2 << 20,
	}
	replayIntent := blackboard.Intent{
		ChallengeID: pid, Generation: source.Generation, Kind: "run_tool", Payload: source.Payload,
	}
	res := d.provider().Run(ctx, opts, replayIntent)
	if res.TimedOut || res.Err != nil {
		detail := "replay failed"
		if res.TimedOut {
			detail = "replay timed out"
		} else if res.Err != nil {
			detail = "replay failed: " + res.Err.Error()
		}
		_, _ = d.Board.AddFlagDerivation(blackboard.FlagDerivation{
			ChallengeID: pid, CandidateID: derivation.CandidateID, FactID: derivation.FactID,
			IntentID: derivation.IntentID, ArtifactID: derivation.ArtifactID, Mode: "derived_script",
			ScriptSHA256: scriptHash, InputSHA256: inputHash, OutputSHA256: outputHash,
			Status: "failed", Detail: detail,
		})
		if d.Session != nil {
			_ = d.Session.Append("flag/replay_failed", pid, map[string]any{"candidate_id": derivation.CandidateID, "detail": detail})
		}
		return false, nil
	}
	var result struct {
		StdoutPath string   `json:"stdout_path"`
		Summary    []string `json:"summary"`
	}
	_ = json.Unmarshal(res.Result, &result)
	output := strings.Join(result.Summary, "\n")
	if result.StdoutPath != "" {
		if data, readErr := os.ReadFile(result.StdoutPath); readErr == nil {
			output += "\n" + string(data)
		}
	}
	output += "\n" + string(res.Result)
	verified := strings.Contains(output, candidate.Flag) || (body != "" && strings.Contains(output, body))
	status := "failed"
	detail := "replay output did not reproduce candidate"
	if verified {
		status = "verified"
		detail = "replay reproduced candidate from source intent"
	}
	_, _ = d.Board.AddFlagDerivation(blackboard.FlagDerivation{
		ChallengeID: pid, CandidateID: derivation.CandidateID, FactID: derivation.FactID,
		IntentID: derivation.IntentID, ArtifactID: derivation.ArtifactID, Mode: "derived_script",
		ScriptSHA256: scriptHash, InputSHA256: inputHash, OutputSHA256: outputHash,
		Status: status, Detail: detail,
	})
	if d.Session != nil {
		_ = d.Session.Append("flag/replay_result", pid, map[string]any{
			"candidate_id": derivation.CandidateID, "status": status, "detail": detail,
		})
	}
	return verified, nil
}

func (m *Machine) groundingDeps() GroundingDeps {
	return GroundingDeps{
		Board:         m.Board,
		Replay:        m.Replay,
		Exec:          m.Exec,
		ReplayMode:    m.Cfg.FlagReplayMode,
		ReplayTimeout: m.Cfg.FlagReplayTimeout,
		Session:       m.Session,
	}
}

// verifyCandidateEvidence keeps the round machine's boolean contract while the
// single implementation lives on GroundingDeps.
func (m *Machine) verifyCandidateEvidence(ctx context.Context, pid string, candidate candidateFlag) (bool, error) {
	verdict, err := m.groundingDeps().verifyCandidateEvidence(ctx, pid, candidate)
	if err != nil {
		return false, err
	}
	return verdict.Grounded, nil
}

// SubmissionOutcome maps one platform answer onto the ledger vocabulary. The
// round machine and the Workbench submission path share this mapping so a
// submission verdict is never re-derived in a second place.
func SubmissionOutcome(res *platform.SubmitResult, err error) (string, int, error) {
	return submissionOutcome(res, err)
}
