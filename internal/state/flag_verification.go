package state

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"cobble/internal/blackboard"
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

func (m *Machine) verificationProvider() ReplayProvider {
	if m.Replay != nil {
		return m.Replay
	}
	return workerReplayProvider{}
}

// verifyCandidateEvidence is the inexpensive fast path first:
//  1. direct literal from a non-script tool/output => verified without replay;
//  2. derived literal from python_script => bounded replay with cache;
//  3. replay mode off => keep the existing literal gate behavior.
func (m *Machine) verifyCandidateEvidence(ctx context.Context, pid string, candidate candidateFlag) (bool, error) {
	record, ok, err := m.Board.GetFlagCandidate(pid, candidate.Flag)
	if err != nil {
		return false, err
	}
	lookupID := candidate.ID
	if record.ID > 0 {
		lookupID = record.ID
	}
	derivations, err := m.Board.ListFlagDerivationsByCandidate(lookupID, 100)
	if err != nil {
		return false, err
	}
	if !ok && len(derivations) == 0 {
		derivations, err = m.Board.ListFlagDerivationsByCandidate(candidate.ID, 100)
		if err != nil {
			return false, err
		}
	}
	for _, d := range derivations {
		if d.Mode == "direct_literal" && d.Status != "failed" {
			if record.ID > 0 {
				_ = m.Board.SetFlagCandidateStatus(record.ID, "grounded_direct", true)
			}
			return true, nil
		}
	}
	// Legacy candidates may predate derivation rows. Load the edge/tool graph
	// only when the fast direct-derivation path did not already succeed.
	edges, err := m.Board.ListEvidenceEdges(pid, candidate.ID, 50)
	if err != nil {
		return false, err
	}
	intents, err := m.Board.ListIntents()
	if err != nil {
		return false, err
	}
	payloadByIntent := make(map[int64]string, len(intents))
	for _, it := range intents {
		payloadByIntent[it.ID] = it.Payload
	}

	// Reconstruct a direct verification from the persisted evidence edge and
	// source tool for candidates created before derivation rows existed.
	for _, edge := range edges {
		artifact, err := m.Board.GetArtifact(edge.ArtifactID)
		if err != nil {
			continue
		}
		tool := payloadToolName(payloadByIntent[artifact.IntentID])
		if tool != "python_script" {
			if record.ID > 0 {
				_ = m.Board.SetFlagCandidateStatus(record.ID, "grounded_direct", true)
			}
			return true, nil
		}
	}

	mode := strings.ToLower(strings.TrimSpace(m.Cfg.FlagReplayMode))
	if mode == "" {
		mode = "fallback"
	}
	if mode == "off" {
		return true, nil
	}
	for _, d := range derivations {
		if d.Mode != "derived_script" || d.Status == "failed" {
			continue
		}
		ok, err := m.replayDerivedScript(ctx, pid, candidate, d)
		if err != nil {
			return false, err
		}
		if ok {
			if record.ID > 0 {
				_ = m.Board.SetFlagCandidateStatus(record.ID, "verified_replay", true)
			}
			return true, nil
		}
	}
	if mode == "strict" {
		return false, fmt.Errorf("candidate has no replayable derivation")
	}
	// fallback mode preserves the current literal gate when replay metadata is
	// unavailable, but never bypasses GateWithPolicy or circular evidence checks.
	return true, nil
}

func (m *Machine) replayDerivedScript(ctx context.Context, pid string, candidate candidateFlag, d blackboard.FlagDerivation) (bool, error) {
	if m.Exec == nil {
		return false, fmt.Errorf("replay: worker executor is not configured")
	}
	intents, err := m.Board.ListIntents()
	if err != nil {
		return false, err
	}
	var source blackboard.Intent
	found := false
	for _, it := range intents {
		if it.ID == d.IntentID {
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
		_, _ = m.Board.AddFlagDerivation(blackboard.FlagDerivation{
			ChallengeID: pid, CandidateID: d.CandidateID, FactID: d.FactID,
			IntentID: d.IntentID, ArtifactID: d.ArtifactID, Mode: "derived_script",
			ScriptSHA256: d.ScriptSHA256, InputSHA256: d.InputSHA256, OutputSHA256: d.OutputSHA256,
			Status: "failed", Detail: "circular: script payload contains candidate literal",
		})
		return false, nil
	}
	scriptHash := stableHash(source.Payload)
	inputHash := d.InputSHA256
	outputHash := stableHash(candidate.Flag)
	cached, err := m.Board.FindVerifiedDerivation(pid, scriptHash, inputHash, outputHash)
	if err != nil {
		return false, err
	}
	if cached {
		return true, nil
	}
	timeout := m.Cfg.FlagReplayTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	opts := worker.Options{
		Self: m.Exec.Opts.Self, Script: m.Exec.Opts.Script, Interpreter: m.Exec.Opts.Interpreter,
		MemLimitMB: m.Exec.Opts.DefaultMemMB, CPULimitSec: m.Exec.Opts.DefaultCPUSec,
		Timeout: timeout, MaxOutputBytes: 2 << 20,
	}
	replayIntent := blackboard.Intent{
		ChallengeID: pid, Generation: source.Generation, Kind: "run_tool", Payload: source.Payload,
	}
	res := m.verificationProvider().Run(ctx, opts, replayIntent)
	if res.TimedOut || res.Err != nil {
		detail := "replay failed"
		if res.TimedOut {
			detail = "replay timed out"
		} else if res.Err != nil {
			detail = "replay failed: " + res.Err.Error()
		}
		_, _ = m.Board.AddFlagDerivation(blackboard.FlagDerivation{
			ChallengeID: pid, CandidateID: d.CandidateID, FactID: d.FactID,
			IntentID: d.IntentID, ArtifactID: d.ArtifactID, Mode: "derived_script",
			ScriptSHA256: scriptHash, InputSHA256: inputHash, OutputSHA256: outputHash,
			Status: "failed", Detail: detail,
		})
		if m.Session != nil {
			_ = m.Session.Append("flag/replay_failed", pid, map[string]any{"candidate_id": d.CandidateID, "detail": detail})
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
	_, _ = m.Board.AddFlagDerivation(blackboard.FlagDerivation{
		ChallengeID: pid, CandidateID: d.CandidateID, FactID: d.FactID,
		IntentID: d.IntentID, ArtifactID: d.ArtifactID, Mode: "derived_script",
		ScriptSHA256: scriptHash, InputSHA256: inputHash, OutputSHA256: outputHash,
		Status: status, Detail: detail,
	})
	if m.Session != nil {
		_ = m.Session.Append("flag/replay_result", pid, map[string]any{
			"candidate_id": d.CandidateID, "status": status, "detail": detail,
		})
	}
	return verified, nil
}
