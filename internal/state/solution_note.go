package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cobble/internal/blackboard"
)

const (
	solutionNoteDir            = "data/solution-notes"
	solutionNoteMaxFacts       = 300
	solutionNoteMaxIntents     = 300
	solutionNoteMaxToolRuns    = 300
	solutionNoteMaxArtifacts   = 80
	solutionNoteMaxSubmissions = 80
	solutionNoteMaxField       = 4000
)

// enqueueSolutionNote keeps production submission latency low while retaining
// a synchronous path for tests and audit-only runs.
func (m *Machine) enqueueSolutionNote(pid string, candidate candidateFlag, submissionID int64, status string, score int, submitErr error) (string, error) {
	if !m.Cfg.AsyncAudit {
		return m.writeSolutionNote(pid, candidate, submissionID, status, score, submitErr)
	}
	m.auditWG.Add(1)
	go func() {
		defer m.auditWG.Done()
		path, err := m.writeSolutionNote(pid, candidate, submissionID, status, score, submitErr)
		if err != nil {
			if m.Logger != nil {
				m.Logger.Warn("async solution note failed", "pid", pid, "submission_id", submissionID, "err", err)
			}
			if m.Session != nil {
				_ = m.Session.Append("solution/note_failed", pid, map[string]any{
					"submission_id": submissionID, "status": status, "error": err.Error(),
				})
			}
			return
		}
		if m.Session != nil {
			_ = m.Session.Append("solution/note_written", pid, map[string]any{
				"submission_id": submissionID, "status": status, "path": relativePath(m.Cfg.Workdir, path), "async": true,
			})
		}
	}()
	return "", nil
}

// writeSolutionNote records the deterministic audit trail for one flag
// submission attempt. The note is rebuilt from persisted state so it can be
// regenerated after crashes without relying on in-memory plan data.
func (m *Machine) writeSolutionNote(pid string, candidate candidateFlag, submissionID int64, status string, score int, submitErr error) (string, error) {
	if m.Board == nil {
		return "", fmt.Errorf("solution note: blackboard is nil")
	}
	if strings.TrimSpace(m.Cfg.Workdir) == "" {
		return "", fmt.Errorf("solution note: workdir is empty")
	}

	challenge, ok, err := m.Board.GetChallenge(pid)
	if err != nil {
		return "", fmt.Errorf("solution note: get challenge: %w", err)
	}
	if !ok {
		return "", fmt.Errorf("solution note: unknown challenge %q", pid)
	}

	facts, err := m.Board.ListFacts(pid, solutionNoteMaxFacts)
	if err != nil {
		return "", fmt.Errorf("solution note: list facts: %w", err)
	}
	intents, err := m.Board.ListIntents()
	if err != nil {
		return "", fmt.Errorf("solution note: list intents: %w", err)
	}
	intents = limitChallengeIntents(intents, pid, solutionNoteMaxIntents)

	toolRuns, err := m.Board.ListToolRuns(solutionNoteMaxToolRuns * 4)
	if err != nil {
		return "", fmt.Errorf("solution note: list tool runs: %w", err)
	}
	toolRuns = limitChallengeToolRuns(toolRuns, pid, solutionNoteMaxToolRuns)

	artifacts, err := m.Board.ListArtifacts(pid, solutionNoteMaxArtifacts)
	if err != nil {
		return "", fmt.Errorf("solution note: list artifacts: %w", err)
	}
	submissions, err := m.Board.ListSubmissions(pid, solutionNoteMaxSubmissions)
	if err != nil {
		return "", fmt.Errorf("solution note: list submissions: %w", err)
	}

	var evidenceEdges []blackboard.EvidenceEdge
	if candidate.ID > 0 {
		evidenceEdges, err = m.Board.ListEvidenceEdges(pid, candidate.ID, 50)
		if err != nil {
			return "", fmt.Errorf("solution note: list evidence: %w", err)
		}
	}
	derivations, err := m.Board.ListFlagDerivationsByChallenge(pid, 100)
	if err != nil {
		return "", fmt.Errorf("solution note: list derivations: %w", err)
	}

	path := solutionNotePath(m.Cfg.Workdir, pid)
	var b strings.Builder
	writeSolutionHeader(&b, m.Cfg.Workdir, path, challenge, candidate, submissionID, status, score, submitErr, submissions)
	writeSolutionEvidence(&b, facts, evidenceEdges, artifacts)
	writeSolutionDerivations(&b, derivations)
	writeSolutionTimeline(&b, m.Cfg.Workdir, intents, toolRuns)
	writeSolutionSubmissions(&b, submissions)
	writeSolutionAuditIndex(&b, m.Cfg.Workdir, challenge, facts, intents, toolRuns, artifacts)

	if err := writeTextAtomic(path, b.String()); err != nil {
		return path, fmt.Errorf("solution note: write %s: %w", path, err)
	}
	return path, nil
}

func writeSolutionHeader(b *strings.Builder, workdir, path string, challenge blackboard.Challenge, candidate candidateFlag, submissionID int64, status string, score int, submitErr error, submissions []blackboard.Submission) {
	title := strings.TrimSpace(challenge.Title)
	if title == "" {
		title = challenge.PID
	}
	b.WriteString("# 解题思路审计 - " + title + "\n\n")
	fmt.Fprintf(b, "- 题目 PID: `%s`\n", inlineText(challenge.PID))
	fmt.Fprintf(b, "- 题目类型: `%s`\n", inlineText(challenge.Type))
	fmt.Fprintf(b, "- 题目目标分值: `%d`\n", challenge.Score)
	fmt.Fprintf(b, "- 当前题目状态: `%s`\n", inlineText(challenge.Status))
	if challenge.AbandonReason != "" {
		fmt.Fprintf(b, "- 状态说明: %s\n", inlineText(challenge.AbandonReason))
	}
	fmt.Fprintf(b, "- 本文生成时间: `%s`\n", time.Now().UTC().Format(time.RFC3339))
	if rel, err := filepath.Rel(workdir, path); err == nil {
		fmt.Fprintf(b, "- 文档路径: `%s`\n", filepath.ToSlash(rel))
	} else {
		fmt.Fprintf(b, "- 文档路径: `%s`\n", filepath.ToSlash(path))
	}
	fmt.Fprintf(b, "- 本次提交台账 ID: `%d`\n", submissionID)
	if candidate.Flag == "" {
		b.WriteString("- 平台同步状态: `already solved`，本轮没有本地提交 flag\n")
	} else {
		fmt.Fprintf(b, "- 本次提交 flag: `%s`\n", inlineText(candidate.Flag))
	}
	fmt.Fprintf(b, "- 本次平台结果: `%s` score=`%d`\n", inlineText(status), score)
	if submitErr != nil {
		fmt.Fprintf(b, "- 本次提交错误: %s\n", inlineText(submitErr.Error()))
	}
	if attempt, ok := submissionByID(submissions, submissionID); ok {
		fmt.Fprintf(b, "- 本次提交时间: `%s`\n", formatUnix(attempt.CreatedAt))
	}

	b.WriteString("\n## 提交结论\n\n")
	if candidate.Flag == "" {
		b.WriteString("平台状态已确认本题完成；本轮没有向平台重新提交候选 flag。本文记录当前工作副本可用的审计信息。\n")
	} else {
		switch status {
		case "accepted":
			fmt.Fprintf(b, "平台接受了候选 flag `%s`，本题应标记为已解决。\n", inlineText(candidate.Flag))
		case "rejected":
			fmt.Fprintf(b, "平台拒绝了候选 flag `%s`。保留本文用于复盘该候选如何产生以及为何不成立。\n", inlineText(candidate.Flag))
		case "unknown":
			fmt.Fprintf(b, "候选 flag `%s` 的提交结果未知，需要人工根据平台状态和审计日志确认。\n", inlineText(candidate.Flag))
		default:
			fmt.Fprintf(b, "候选 flag `%s` 的提交过程出现错误，需要人工根据平台状态和审计日志确认。\n", inlineText(candidate.Flag))
		}
	}
}

func writeSolutionEvidence(b *strings.Builder, facts []blackboard.Fact, edges []blackboard.EvidenceEdge, artifacts []blackboard.Artifact) {
	b.WriteString("\n## 候选 Flag 证据链\n\n")
	if len(edges) == 0 && len(facts) == 1 && facts[0].Content == "platform reports challenge already solved" {
		b.WriteString("- 平台同步为 already solved；本轮没有本地候选 flag 或证据链。\n")
	} else if len(edges) == 0 {
		b.WriteString("- 未记录到该候选 flag 的 artifact evidence edge。\n")
	} else {
		for _, edge := range edges {
			fmt.Fprintf(b, "- fact `#%d` -> artifact `%s` chunk=`%d` relation=`%s`\n",
				edge.FactID, inlineText(edge.ArtifactID), edge.ChunkID, inlineText(edge.Relation))
		}
	}

	b.WriteString("\n## 关键事实时间线\n\n")
	if len(facts) == 0 {
		b.WriteString("- 无 facts。\n")
	} else {
		for _, fact := range facts {
			fmt.Fprintf(b, "- `fact#%d` time=`%s` source=`%s` confidence=`%.2f`\n",
				fact.ID, formatUnix(fact.CreatedAt), inlineText(fact.Source), fact.Confidence)
			writeIndentedBlock(b, fact.Content, "  ")
		}
	}

	b.WriteString("\n## 原始证据文件\n\n")
	if len(artifacts) == 0 {
		b.WriteString("- 无 artifacts。\n")
		return
	}
	for _, artifact := range artifacts {
		fmt.Fprintf(b, "- `%s` kind=`%s` bytes=`%d` sha256=`%s`\n",
			inlineText(artifact.ArtifactID), inlineText(artifact.Kind), artifact.Bytes, inlineText(shortDigest(artifact.SHA256)))
		if artifact.Path != "" {
			fmt.Fprintf(b, "  - path: `%s`\n", inlineText(artifact.Path))
		}
		if artifact.Metadata != "" {
			fmt.Fprintf(b, "  - metadata: `%s`\n", inlineText(truncateText(artifact.Metadata, 500)))
		}
	}
}

func writeSolutionTimeline(b *strings.Builder, workdir string, intents []blackboard.Intent, toolRuns []blackboard.ToolRun) {
	b.WriteString("\n## 执行与推理时间线\n\n")
	if len(intents) == 0 {
		b.WriteString("- 无 intents。\n")
	} else {
		for _, intent := range intents {
			fmt.Fprintf(b, "- `intent#%d` direction=`%s` kind=`%s` status=`%s` attempts=`%d` created=`%s` updated=`%s`\n",
				intent.ID, inlineText(intent.Direction), inlineText(intent.Kind), inlineText(intent.Status),
				intent.Attempts, formatUnix(intent.CreatedAt), formatUnix(intent.UpdatedAt))
			if intent.Payload != "" && intent.Payload != "{}" {
				fmt.Fprintf(b, "  - payload: `%s`\n", inlineText(truncateText(intent.Payload, solutionNoteMaxField)))
			}
			if stdout, stderr := intentToolPaths(intent.Result); stdout != "" || stderr != "" {
				if stdout != "" {
					fmt.Fprintf(b, "  - stdout: `%s`\n", relativePath(workdir, stdout))
				}
				if stderr != "" {
					fmt.Fprintf(b, "  - stderr: `%s`\n", relativePath(workdir, stderr))
				}
			}
			if intent.Result != "" {
				fmt.Fprintf(b, "  - result: `%s`\n", inlineText(truncateText(intent.Result, 1000)))
			}
			if intent.Error != "" {
				fmt.Fprintf(b, "  - error: `%s`\n", inlineText(truncateText(intent.Error, 1000)))
			}
			if intent.BlockedReason != "" {
				fmt.Fprintf(b, "  - blocked: `%s`\n", inlineText(truncateText(intent.BlockedReason, 1000)))
			}
		}
	}

	b.WriteString("\n## 工具执行审计\n\n")
	if len(toolRuns) == 0 {
		b.WriteString("- 无 tool runs。\n")
		return
	}
	for _, run := range toolRuns {
		fmt.Fprintf(b, "- `toolrun#%d` intent=`#%d` tool=`%s` exit=`%d` duration=`%dms` rss=`%dKB` stdout=`%dB` stderr=`%dB` warnings=`%d` errors=`%d`\n",
			run.ID, run.IntentID, inlineText(run.Tool), run.ExitCode, run.DurationMS, run.RSSKB,
			run.StdoutBytes, run.StderrBytes, run.StderrWarningCount, run.StderrErrorCount)
		if run.ErrorSignature != "" {
			fmt.Fprintf(b, "  - error signature: `%s`\n", inlineText(truncateText(run.ErrorSignature, 1000)))
		}
	}
}

func writeSolutionDerivations(b *strings.Builder, derivations []blackboard.FlagDerivation) {
	b.WriteString("\n## 推导验证\n\n")
	if len(derivations) == 0 {
		b.WriteString("- 无 derivation records。\n")
		return
	}
	for _, d := range derivations {
		fmt.Fprintf(b, "- `#%d` candidate=`%d` mode=`%s` status=`%s` intent=`%d` artifact=`%s` script_sha256=`%s` output_sha256=`%s` detail=%s\n",
			d.ID, d.CandidateID, inlineText(d.Mode), inlineText(d.Status), d.IntentID, inlineText(d.ArtifactID),
			inlineText(d.ScriptSHA256), inlineText(d.OutputSHA256), inlineText(d.Detail))
	}
}

func writeSolutionSubmissions(b *strings.Builder, submissions []blackboard.Submission) {
	b.WriteString("\n## 提交台账\n\n")
	if len(submissions) == 0 {
		b.WriteString("- 无 submission records。\n")
		return
	}
	for _, submission := range submissions {
		fmt.Fprintf(b, "- `#%d` status=`%s` score=`%d` time=`%s` flag=`%s`\n",
			submission.ID, inlineText(submission.Status), submission.Score, formatUnix(submission.CreatedAt), inlineText(submission.Flag))
	}
}

func writeSolutionAuditIndex(b *strings.Builder, workdir string, challenge blackboard.Challenge, facts []blackboard.Fact, intents []blackboard.Intent, runs []blackboard.ToolRun, artifacts []blackboard.Artifact) {
	b.WriteString("\n## 审计索引\n\n")
	fmt.Fprintf(b, "- challenge generation: `%d` created=`%s` updated=`%s`\n",
		challenge.Generation, formatUnix(challenge.CreatedAt), formatUnix(challenge.UpdatedAt))
	fmt.Fprintf(b, "- session events: `%s`\n", relativePath(workdir, filepath.Join(workdir, "data", "sessions")))
	fmt.Fprintf(b, "- model calls: `%s`\n", relativePath(workdir, filepath.Join(workdir, "data", "model-calls", "model-calls.jsonl")))
	fmt.Fprintf(b, "- raw tool logs: `%s`\n", relativePath(workdir, filepath.Join(workdir, "data", "tool-logs")))
	fmt.Fprintf(b, "- counts: facts=`%d` intents=`%d` tool_runs=`%d` artifacts=`%d`\n",
		len(facts), len(intents), len(runs), len(artifacts))
}

func latestAcceptedSubmissionID(board *blackboard.Blackboard, pid string) (int64, error) {
	if board == nil {
		return 0, nil
	}
	submissions, err := board.ListSubmissions(pid, solutionNoteMaxSubmissions)
	if err != nil {
		return 0, err
	}
	for _, submission := range submissions {
		if submission.Status == "accepted" {
			return submission.ID, nil
		}
	}
	return 0, nil
}

func solutionNotePath(workdir, pid string) string {
	safe := safePathSegment(pid)
	if safe == "" {
		safe = "unknown"
	}
	if safe != pid {
		safe += "-" + shortSHA(pid)
	}
	return filepath.Join(workdir, solutionNoteDir, safe+".md")
}

func safePathSegment(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	return strings.Trim(b.String(), "._-")
}

func limitChallengeIntents(intents []blackboard.Intent, pid string, limit int) []blackboard.Intent {
	filtered := make([]blackboard.Intent, 0, len(intents))
	for _, intent := range intents {
		if intent.ChallengeID == pid {
			filtered = append(filtered, intent)
		}
	}
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	return filtered
}

func limitChallengeToolRuns(runs []blackboard.ToolRun, pid string, limit int) []blackboard.ToolRun {
	filtered := make([]blackboard.ToolRun, 0, len(runs))
	for _, run := range runs {
		if run.ChallengeID == pid {
			filtered = append(filtered, run)
		}
	}
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	for i, j := 0, len(filtered)-1; i < j; i, j = i+1, j-1 {
		filtered[i], filtered[j] = filtered[j], filtered[i]
	}
	return filtered
}

func intentToolPaths(result string) (string, string) {
	if result == "" {
		return "", ""
	}
	var parsed struct {
		StdoutPath string `json:"stdout_path"`
		StderrPath string `json:"stderr_path"`
	}
	if err := json.Unmarshal([]byte(result), &parsed); err != nil {
		return "", ""
	}
	return parsed.StdoutPath, parsed.StderrPath
}

func submissionByID(submissions []blackboard.Submission, id int64) (blackboard.Submission, bool) {
	for _, submission := range submissions {
		if submission.ID == id {
			return submission, true
		}
	}
	return blackboard.Submission{}, false
}

func writeIndentedBlock(b *strings.Builder, content, indent string) {
	content = strings.TrimSpace(truncateText(content, solutionNoteMaxField))
	if content == "" {
		content = "(empty)"
	}
	fence := "~~~"
	for strings.Contains(content, fence) {
		fence += "~"
	}
	fmt.Fprintf(b, "%s%s\n", indent, fence)
	for _, line := range strings.Split(content, "\n") {
		fmt.Fprintf(b, "%s%s\n", indent, line)
	}
	fmt.Fprintf(b, "%s%s\n", indent, fence)
}

func writeTextAtomic(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func relativePath(workdir, path string) string {
	if path == "" {
		return ""
	}
	if rel, err := filepath.Rel(workdir, path); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}

func formatUnix(seconds int64) string {
	if seconds <= 0 {
		return "-"
	}
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

func inlineText(value string) string {
	value = strings.TrimSpace(strings.Join(strings.Fields(value), " "))
	value = strings.ReplaceAll(value, "`", "'")
	return truncateText(value, solutionNoteMaxField)
}

func truncateText(value string, max int) string {
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max] + "... [truncated]"
}

func shortSHA(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])[:12]
}

func shortDigest(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= 12 {
		return value
	}
	return value[:12]
}
