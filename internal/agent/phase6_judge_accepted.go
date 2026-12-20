package agent

// Host-attested platform acceptance receipts (phase 6).
//
// The model may never manufacture an acceptance receipt. The governed
// platform_acceptance tool lets the host read the core submissions ledger and
// cross-check the contest platform's own challenge detail; only when both agree
// on a real accepted submission does the host emit a receipt. report_outcome
// (verification_level=accepted) accepts only such host receipts, and re-verifies
// them against the host ledger and platform at report time.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/platform"
)

const (
	platformAcceptanceTool   = "platform_acceptance"
	acceptanceReceiptVersion = 1
	acceptanceReceiptKind    = "platform_acceptance"
	acceptanceReceiptPrefix  = "acc-"
	acceptanceReceiptSource  = "submissions_ledger+platform_query"
	acceptanceErrUnavailable = "平台接受不可用：未配置平台（COBBLE_PLATFORM_URL/COBBLE_UID/COBBLE_PASSWORD）；accepted 需要宿主 platform_acceptance 回执"
)

// acceptanceReceipt is the host-attested structure. Every field is derived by
// the host from the submissions ledger and the platform challenge detail; none
// of it comes from model prose.
type acceptanceReceipt struct {
	Version               int    `json:"version"`
	Kind                  string `json:"kind"`
	ReceiptID             string `json:"receipt_id"`
	RequestedChallengeID  string `json:"requested_challenge_id"`
	ChallengeID           string `json:"challenge_id"`
	PlatformID            string `json:"platform_id"`
	SubmissionID          int64  `json:"submission_id"`
	FlagSHA256            string `json:"flag_sha256"`
	Score                 int    `json:"score"`
	Status                string `json:"status"`
	Source                string `json:"source"`
	AcceptedAt            int64  `json:"accepted_at"`
	VerifiedAt            int64  `json:"verified_at"`
	PlatformAlreadySolved bool   `json:"platform_already_solved"`
	PlatformScore         int    `json:"platform_score,omitempty"`
	PlatformTitle         string `json:"platform_title,omitempty"`
}

func (e *Engine) platformConfigured() bool {
	return e != nil && e.cfg.Platform != nil && strings.TrimSpace(e.cfg.Platform.BaseURL) != ""
}

func (e *Engine) acceptancePlatformClient() (*platform.Client, error) {
	if !e.platformConfigured() {
		return nil, errors.New(acceptanceErrUnavailable)
	}
	client, err := platform.New(*e.cfg.Platform)
	if err != nil {
		return nil, fmt.Errorf("平台接受不可用：平台配置无效（%v）；accepted 需要真实平台回执", err)
	}
	return client, nil
}

// acceptanceTarget is a resolved challenge reference. LedgerKeys lists the
// possible submissions-ledger keys (workbench challenge id and/or platform pid).
type acceptanceTarget struct {
	Requested   string
	WorkbenchID string
	PlatformID  string
	LedgerKeys  []string
}

func appendLedgerKey(keys []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return keys
	}
	for _, k := range keys {
		if k == value {
			return keys
		}
	}
	return append(keys, value)
}

// resolveAcceptanceTarget maps a model-supplied challenge reference to the
// host ledger key(s) and platform pid. It never trusts model text as a receipt;
// it only resolves identifiers used to query host facts.
func (e *Engine) resolveAcceptanceTarget(input string) (acceptanceTarget, error) {
	target := strings.TrimSpace(input)
	out := acceptanceTarget{Requested: target}
	if target == "" {
		return out, errors.New("challenge_id is required")
	}
	if target == platformAcceptanceTool {
		return out, errors.New("invalid challenge_id")
	}
	if wb, ok, err := e.board.GetWorkbenchChallenge(target); err != nil {
		return out, err
	} else if ok {
		out.WorkbenchID = wb.ID
		out.PlatformID = strings.TrimSpace(wb.ExternalID)
		out.LedgerKeys = appendLedgerKey(out.LedgerKeys, wb.ID)
		out.LedgerKeys = appendLedgerKey(out.LedgerKeys, out.PlatformID)
		return out, nil
	}
	if wb, ok, err := e.board.FindWorkbenchChallengeByExternalID(target); err != nil {
		return out, err
	} else if ok {
		out.WorkbenchID = wb.ID
		out.PlatformID = strings.TrimSpace(wb.ExternalID)
		out.LedgerKeys = appendLedgerKey(out.LedgerKeys, wb.ID)
		out.LedgerKeys = appendLedgerKey(out.LedgerKeys, out.PlatformID)
		return out, nil
	}
	out.LedgerKeys = appendLedgerKey(out.LedgerKeys, target)
	if platform.ValidateObjectID(target) == nil {
		out.PlatformID = target
	}
	return out, nil
}

// findAcceptedSubmission returns the newest accepted ledger row across keys. It
// also reports the most recent non-accepted status for a clearer failure.
func findAcceptedSubmission(board *blackboard.Blackboard, keys []string) (blackboard.Submission, bool, string, error) {
	var best blackboard.Submission
	found := false
	observed := ""
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		sub, ok, err := board.LatestAcceptedSubmission(key)
		if err != nil {
			return blackboard.Submission{}, false, observed, err
		}
		if ok && (!found || sub.ID > best.ID) {
			best, found = sub, true
		}
		if rows, err := board.ListSubmissions(key, 20); err == nil && observed == "" {
			for _, row := range rows {
				if row.Status != "accepted" {
					observed = row.Status
					break
				}
			}
		}
	}
	return best, found, observed, nil
}

// executePlatformAcceptance is the governed host tool. It is read-only toward
// the platform (challenge detail only, never SubmitFlag) and issues a receipt
// only when the host ledger has an accepted row and the platform confirms the
// challenge is solved.
func (e *Engine) executePlatformAcceptance(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		_ = e.board.AppendAgentAudit(call.SessionID, "toolbroker", "platform.acceptance_denied", call.ToolName, mustJSON(map[string]any{
			"challenge_id": truncateText(RedactResearchText(string(call.Input)), 200), "reason": truncateText(RedactResearchText(msg), 300),
		}))
		return ToolOutcome{Output: msg, IsError: true, Status: "failed"}, nil
	}
	if len(call.Input) > 4096 {
		return fail("invalid platform_acceptance arguments: input too large")
	}
	var in struct {
		ChallengeID string `json:"challenge_id"`
	}
	if err := strictResearchJSON(call.Input, &in); err != nil || strings.TrimSpace(in.ChallengeID) == "" {
		return fail("invalid platform_acceptance arguments: challenge_id is required and no other fields are accepted; this tool never submits flags")
	}
	if !e.platformConfigured() {
		return fail(acceptanceErrUnavailable)
	}
	client, err := e.acceptancePlatformClient()
	if err != nil {
		return fail(err.Error())
	}
	target, err := e.resolveAcceptanceTarget(in.ChallengeID)
	if err != nil {
		return fail("invalid platform_acceptance target: " + err.Error())
	}
	sub, found, observed, err := findAcceptedSubmission(e.board, target.LedgerKeys)
	if err != nil {
		return fail("平台接受不可用：读取宿主 submissions 台账失败")
	}
	if !found {
		hint := "宿主 submissions 台账中未找到该题目的 accepted 记录"
		if observed != "" {
			hint += "（最近提交状态: " + observed + "）"
		}
		return fail("平台接受不可用：" + hint + "；仅平台显示已解或模型自述不能生成回执，请先经宿主提交流程获得平台 accepted 判定")
	}
	pid := strings.TrimSpace(target.PlatformID)
	if pid == "" {
		if platform.ValidateObjectID(strings.TrimSpace(sub.ChallengeID)) == nil {
			pid = strings.TrimSpace(sub.ChallengeID)
		}
	}
	if pid == "" {
		return fail("平台接受不可用：无法将题目映射到平台 pid（请在 workbench 题目上配置 external_id 或直接传入平台 pid）")
	}
	if err := platform.ValidateObjectID(pid); err != nil {
		return fail("平台接受不可用：平台 pid 无效（" + err.Error() + "）")
	}
	detail, err := client.ChallengeDetail(ctx, pid)
	if err != nil {
		return fail("平台接受不可用：平台校验失败（" + err.Error() + "）；未生成回执")
	}
	if detail == nil || !detail.AlreadySolved {
		return fail("平台接受不可用：平台未报告该题目为已解决（already_solved=false）；拒绝生成 accepted 回执")
	}
	receipt := acceptanceReceipt{
		Version: acceptanceReceiptVersion, Kind: acceptanceReceiptKind,
		ReceiptID:             acceptanceReceiptPrefix + run.ID,
		RequestedChallengeID:  target.Requested,
		ChallengeID:           sub.ChallengeID,
		PlatformID:            pid,
		SubmissionID:          sub.ID,
		FlagSHA256:            sha256HexString(sub.Flag),
		Score:                 sub.Score,
		Status:                "accepted",
		Source:                acceptanceReceiptSource,
		AcceptedAt:            sub.CreatedAt,
		VerifiedAt:            time.Now().Unix(),
		PlatformAlreadySolved: true,
		PlatformScore:         detail.Score,
		PlatformTitle:         truncateText(RedactResearchText(detail.Title), 200),
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return fail("平台接受回执序列化失败")
	}
	_ = e.board.AppendAgentAudit(call.SessionID, "toolbroker", "platform.acceptance_issued", call.ToolName, mustJSON(map[string]any{
		"receipt_id": receipt.ReceiptID, "challenge_id": receipt.ChallengeID, "platform_id": receipt.PlatformID,
		"submission_id": receipt.SubmissionID, "flag_sha256": receipt.FlagSHA256, "score": receipt.Score,
		"status": receipt.Status, "source": receipt.Source, "platform_already_solved": receipt.PlatformAlreadySolved,
	}))
	return ToolOutcome{Output: string(raw)}, nil
}

func parseAcceptanceReceipt(text string) (acceptanceReceipt, error) {
	var r acceptanceReceipt
	raw := strings.TrimSpace(text)
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return acceptanceReceipt{}, errors.New("acceptance receipt is not valid JSON")
	}
	if r.Version != acceptanceReceiptVersion || r.Kind != acceptanceReceiptKind {
		return acceptanceReceipt{}, errors.New("acceptance receipt has invalid version/kind")
	}
	if r.Status != "accepted" || !r.PlatformAlreadySolved {
		return acceptanceReceipt{}, errors.New("acceptance receipt is not an accepted platform verdict")
	}
	if strings.TrimSpace(r.ReceiptID) == "" || strings.TrimSpace(r.ChallengeID) == "" || strings.TrimSpace(r.PlatformID) == "" || strings.TrimSpace(r.FlagSHA256) == "" {
		return acceptanceReceipt{}, errors.New("acceptance receipt is missing required host fields")
	}
	if r.SubmissionID <= 0 || r.AcceptedAt <= 0 || r.Score < 0 {
		return acceptanceReceipt{}, errors.New("acceptance receipt has invalid submission metadata")
	}
	return r, nil
}

func sameAcceptanceReceipt(a, b acceptanceReceipt) bool {
	return a.Version == b.Version && a.Kind == b.Kind && a.ReceiptID == b.ReceiptID &&
		a.RequestedChallengeID == b.RequestedChallengeID && a.ChallengeID == b.ChallengeID &&
		a.PlatformID == b.PlatformID && a.SubmissionID == b.SubmissionID && a.FlagSHA256 == b.FlagSHA256 &&
		a.Score == b.Score && a.Status == b.Status && a.Source == b.Source &&
		a.AcceptedAt == b.AcceptedAt && a.VerifiedAt == b.VerifiedAt &&
		a.PlatformAlreadySolved == b.PlatformAlreadySolved && a.PlatformScore == b.PlatformScore
}

// readObservationReceipt reads the host-created observation file and extracts
// the receipt string the model saw. It is cross-checked against the host DB
// tool run so tampering with state/evidence files cannot forge a receipt.
func (e *Engine) readObservationReceipt(refSessionID string, obs ResearchToolEvidence) (acceptanceReceipt, error) {
	sessionDir := e.sessionDir(refSessionID)
	if !withinRoot(sessionDir, filepath.Join(sessionDir, filepath.FromSlash(obs.Path))) {
		return acceptanceReceipt{}, errors.New("acceptance observation path escapes session")
	}
	data, err := os.ReadFile(filepath.Join(sessionDir, filepath.FromSlash(obs.Path)))
	if err != nil {
		return acceptanceReceipt{}, errors.New("acceptance observation file is unreadable")
	}
	var captured struct {
		Tool    string `json:"tool"`
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	if err := json.Unmarshal(data, &captured); err != nil {
		return acceptanceReceipt{}, errors.New("acceptance observation file is invalid")
	}
	if captured.Tool != platformAcceptanceTool || captured.IsError {
		return acceptanceReceipt{}, errors.New("acceptance observation is not a successful platform_acceptance result")
	}
	return parseAcceptanceReceipt(captured.Result)
}

// verifyAcceptanceRef checks one evidence reference as a host receipt: the
// observation must belong to the allowed tree, be a successful
// platform_acceptance call, match the host tool run and observation file, and
// match the host ledger accepted row. full=true additionally re-queries the
// platform for acceptance_evidence.
func (e *Engine) verifyAcceptanceRef(ctx context.Context, sessionID string, ref outcomeEvidenceRef, allowed map[string]bool, full bool) (acceptanceReceipt, error) {
	if strings.TrimSpace(ref.ID) == "" {
		return acceptanceReceipt{}, errors.New("missing acceptance evidence id")
	}
	if ref.SessionID == "" {
		ref.SessionID = sessionID
	}
	if !allowed[ref.SessionID] {
		return acceptanceReceipt{}, errors.New("证据会话不属于当前会话或其后代委派树")
	}
	mem, err := NewResearchMemory(e.sessionDir(ref.SessionID))
	if err != nil {
		return acceptanceReceipt{}, errors.New("无法读取证据目录")
	}
	state, err := mem.Snapshot()
	if err != nil {
		return acceptanceReceipt{}, err
	}
	var obs *ResearchToolEvidence
	for i := range state.Observations {
		if state.Observations[i].ID == ref.ID {
			obs = &state.Observations[i]
			break
		}
	}
	if obs == nil {
		return acceptanceReceipt{}, fmt.Errorf("证据 %s 不存在，请用 research_recall 查询真实编号", ref.ID)
	}
	if health := mem.localEvidenceHealth(obs.Path, obs.SHA256, obs.Bytes); health != "current" {
		return acceptanceReceipt{}, fmt.Errorf("证据 %s 内容发生变化或不可读取", ref.ID)
	}
	if obs.IsError || obs.Tool != platformAcceptanceTool {
		return acceptanceReceipt{}, errors.New("accepted 只能引用宿主 platform_acceptance 生成的成功回执；普通工具证据/失败证据无效")
	}
	if strings.TrimSpace(obs.ToolRunID) == "" || strings.TrimSpace(obs.EvidenceID) == "" {
		return acceptanceReceipt{}, errors.New("acceptance evidence is not linked to a host tool run")
	}
	run, ok, err := e.board.GetAgentToolRun(obs.ToolRunID)
	if err != nil {
		return acceptanceReceipt{}, err
	}
	if !ok || run.SessionID != ref.SessionID || run.ToolName != platformAcceptanceTool || run.Status != "completed" {
		return acceptanceReceipt{}, errors.New("acceptance evidence has no matching successful host tool run")
	}
	if run.EvidenceID == "" || run.EvidenceID != obs.EvidenceID {
		return acceptanceReceipt{}, errors.New("acceptance evidence is not linked to the host evidence row")
	}
	dbReceipt, err := parseAcceptanceReceipt(run.Output)
	if err != nil {
		return acceptanceReceipt{}, fmt.Errorf("acceptance receipt is not host-issued: %v", err)
	}
	if dbReceipt.ReceiptID != acceptanceReceiptPrefix+run.ID {
		return acceptanceReceipt{}, errors.New("acceptance receipt id does not match the host tool run")
	}
	var input struct {
		ChallengeID string `json:"challenge_id"`
	}
	if err := strictResearchJSON([]byte(run.InputJSON), &input); err != nil || strings.TrimSpace(input.ChallengeID) == "" {
		return acceptanceReceipt{}, errors.New("acceptance tool run input is invalid")
	}
	if dbReceipt.RequestedChallengeID != strings.TrimSpace(input.ChallengeID) {
		return acceptanceReceipt{}, errors.New("acceptance receipt does not match the tool call challenge")
	}
	obsReceipt, err := e.readObservationReceipt(ref.SessionID, *obs)
	if err != nil {
		return acceptanceReceipt{}, err
	}
	if !sameAcceptanceReceipt(dbReceipt, obsReceipt) {
		return acceptanceReceipt{}, errors.New("acceptance observation does not match the host receipt row")
	}
	if err := e.verifyReceiptLedger(dbReceipt); err != nil {
		return acceptanceReceipt{}, err
	}
	if full {
		if err := e.verifyReceiptPlatform(ctx, dbReceipt); err != nil {
			return acceptanceReceipt{}, err
		}
	}
	return dbReceipt, nil
}

// verifyReceiptLedger re-checks the receipt against the host submissions ledger:
// exact submission id, accepted status, challenge key, flag hash, score and
// acceptance time must all agree with a real accepted row.
func (e *Engine) verifyReceiptLedger(r acceptanceReceipt) error {
	sub, ok, err := e.board.GetSubmission(r.SubmissionID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("acceptance receipt does not match an accepted record in the host submissions ledger")
	}
	if sub.ChallengeID != r.ChallengeID || sub.Status != "accepted" || sub.Score != r.Score || sub.CreatedAt != r.AcceptedAt {
		return errors.New("acceptance receipt does not match the accepted host submission record")
	}
	if sha256HexString(sub.Flag) != r.FlagSHA256 {
		return errors.New("acceptance receipt flag hash does not match the accepted submission")
	}
	return nil
}

// verifyReceiptPlatform re-queries the platform challenge detail and requires
// the platform to still report the challenge as solved. Platform config is
// mandatory: without it accepted is unavailable, never silently accepted.
func (e *Engine) verifyReceiptPlatform(ctx context.Context, r acceptanceReceipt) error {
	client, err := e.acceptancePlatformClient()
	if err != nil {
		return err
	}
	if err := platform.ValidateObjectID(r.PlatformID); err != nil {
		return errors.New("acceptance receipt has an invalid platform id")
	}
	detail, err := client.ChallengeDetail(ctx, r.PlatformID)
	if err != nil {
		return fmt.Errorf("平台接受不可用：平台校验失败（%v）", err)
	}
	if detail == nil || !detail.AlreadySolved {
		return errors.New("平台未报告该题目为已解决（already_solved=false）；拒绝 accepted 回执")
	}
	if wb, ok, err := e.board.GetWorkbenchChallenge(r.ChallengeID); err != nil {
		return err
	} else if ok && strings.TrimSpace(wb.ExternalID) != "" && strings.TrimSpace(wb.ExternalID) != r.PlatformID {
		return errors.New("acceptance receipt platform id does not match the workbench challenge external id")
	}
	return nil
}

// validateAcceptedOutcome is the accepted branch of outcome validation. For
// accepted, every evidence item must be a host platform_acceptance receipt and
// acceptance_evidence must additionally re-verify against the platform.
func (e *Engine) validateAcceptedOutcome(ctx context.Context, sessionID string, o *outcomeReport, allowed map[string]bool) error {
	if o.AcceptanceEvidence == nil || strings.TrimSpace(o.AcceptanceEvidence.ID) == "" {
		return errors.New("平台接受需要宿主 platform_acceptance 回执作为 acceptance_evidence；普通工具证据无效")
	}
	if o.AcceptanceEvidence.SessionID == "" {
		o.AcceptanceEvidence.SessionID = sessionID
	}
	if !allowed[o.AcceptanceEvidence.SessionID] {
		return errors.New("证据会话不属于当前会话或其后代委派树")
	}
	listed := false
	for i := range o.Evidence {
		ref := &o.Evidence[i]
		if ref.SessionID == "" {
			ref.SessionID = sessionID
		}
		if ref.SessionID == o.AcceptanceEvidence.SessionID && ref.ID == o.AcceptanceEvidence.ID {
			listed = true
		}
	}
	if !listed {
		return errors.New("分级验证证据必须同时列入 evidence")
	}
	for i := range o.Evidence {
		ref := o.Evidence[i]
		full := ref.SessionID == o.AcceptanceEvidence.SessionID && ref.ID == o.AcceptanceEvidence.ID
		if _, err := e.verifyAcceptanceRef(ctx, sessionID, ref, allowed, full); err != nil {
			return err
		}
	}
	return nil
}
