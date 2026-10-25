package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"cobble/internal/blackboard"
)

func (o *Orchestrator) persistCandidateFlags(pid string, flags []string) error {
	seen := make(map[string]bool, len(flags))
	for _, raw := range flags {
		flag := strings.TrimSpace(raw)
		if flag == "" || seen[flag] {
			continue
		}
		seen[flag] = true
		factID, err := o.Board.AddFactReturningID(pid, "candidate flag: "+flag, "model", 0.9)
		if err != nil {
			return err
		}
		if err := o.Board.LinkFactToMatchingArtifacts(pid, factID, flag); err != nil {
			return err
		}
		if err := o.Board.LinkFactToSupportingFacts(pid, factID, candidateEvidenceNeedles(flag)); err != nil {
			return err
		}
		candidateID, err := o.Board.AddFlagCandidate(blackboard.FlagCandidate{
			ChallengeID: pid, SourceFactID: factID, Flag: flag,
			Body: candidateBody(flag), Status: "persisted",
		})
		if err != nil {
			return err
		}
		if err := o.recordCandidateDerivations(pid, candidateID, factID, flag); err != nil {
			return err
		}
		if o.Session != nil {
			_ = o.Session.Append("flag/candidate_persisted", pid, map[string]any{
				"candidate_id": candidateID, "fact_id": factID, "flag_sha256": stableHash(flag),
			})
		}
	}
	return nil
}

func (o *Orchestrator) recordCandidateDerivations(pid string, candidateID, factID int64, flag string) error {
	edges, err := o.Board.ListEvidenceEdges(pid, factID, 50)
	if err != nil {
		return err
	}
	intents, err := o.Board.ListIntents()
	if err != nil {
		return err
	}
	payloadByIntent := make(map[int64]string, len(intents))
	for _, it := range intents {
		payloadByIntent[it.ID] = it.Payload
	}
	existing, err := o.Board.ListFlagDerivationsByCandidate(candidateID, 100)
	if err != nil {
		return err
	}
	recorded := make(map[string]bool, len(existing))
	for _, d := range existing {
		recorded[fmt.Sprintf("%d|%s|%s", d.IntentID, d.ArtifactID, d.Mode)] = true
	}
	direct := false
	outputHash := stableHash(flag)
	for _, edge := range edges {
		if edge.StartOffset >= edge.EndOffset {
			continue
		}
		artifact, err := o.Board.GetArtifact(edge.ArtifactID)
		if err != nil || artifact.Kind == "tool_stderr" {
			continue
		}
		payload := payloadByIntent[artifact.IntentID]
		tool := payloadToolName(payload)
		mode := "direct_literal"
		scriptHash := ""
		if tool == "python_script" {
			mode = "derived_script"
			scriptHash = stableHash(payload)
		} else {
			direct = true
		}
		key := fmt.Sprintf("%d|%s|%s", artifact.IntentID, artifact.ArtifactID, mode)
		if recorded[key] {
			continue
		}
		status := "recorded"
		if mode == "direct_literal" {
			status = "verified"
		}
		if _, err := o.Board.AddFlagDerivation(blackboard.FlagDerivation{
			ChallengeID: pid, CandidateID: candidateID, FactID: factID,
			IntentID: artifact.IntentID, ArtifactID: artifact.ArtifactID, Mode: mode,
			ScriptSHA256: scriptHash, InputSHA256: artifact.SHA256, OutputSHA256: outputHash,
			Status: status,
		}); err != nil {
			return err
		}
		recorded[key] = true
	}
	status := "needs_replay"
	if direct {
		status = "grounded_direct"
	} else if len(edges) == 0 {
		status = "persisted"
	}
	return o.Board.SetFlagCandidateStatus(candidateID, status, direct)
}

func payloadToolName(payload string) string {
	var p struct {
		Tool string `json:"tool"`
	}
	if json.Unmarshal([]byte(payload), &p) != nil {
		return ""
	}
	return p.Tool
}

func candidateBody(flag string) string {
	flag = strings.TrimSpace(flag)
	if start := strings.IndexByte(flag, '{'); start >= 0 && strings.HasSuffix(flag, "}") {
		return flag[start+1 : len(flag)-1]
	}
	if start := strings.Index(flag, "::"); start >= 0 {
		return flag[start+2:]
	}
	return ""
}

func stableHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
