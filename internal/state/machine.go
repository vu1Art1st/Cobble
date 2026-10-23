// Machine: the full round state machine —
// FETCH ROUND → DETAIL → TRIAGE (bootstrap) → EXECUTE → REASON → SUBMIT →
// ROUND END / EXPIRED, with kill-safe SQLite recovery and flag grounding.
package state

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/gateway"
	"cobble/internal/grounding"
	"cobble/internal/harness"
	"cobble/internal/platform"
	"cobble/internal/worker"
)

// PlatformClient is the platform surface the machine drives.
type PlatformClient interface {
	ListChallenges(ctx context.Context) ([]platform.Problem, error)
	ChallengeDetail(ctx context.Context, pid string) (*platform.ChallengeDetail, error)
	DownloadAttachment(ctx context.Context, rawURL, destDir string) (string, error)
	SubmitFlag(ctx context.Context, pid, flag string) (*platform.SubmitResult, error)
}

// MachineConfig configures the round machine.
type MachineConfig struct {
	Workdir              string
	RoundDuration        time.Duration
	RoundDeadline        time.Time
	WrapUpLead           time.Duration
	PollInterval         time.Duration
	MaxReasonPerRound    int
	MaxIdleReasonRetries int
	ParallelReasons      int
}

// Machine runs one full round. All state lives in SQLite, so a kill -9 just
// means starting a new Machine with the same database: challenges, intents,
// facts, tool runs, and the submission ledger survive.
type Machine struct {
	Platform           PlatformClient
	Board              *blackboard.Blackboard
	Orch               *Orchestrator
	Exec               *worker.Executor
	Cfg                MachineConfig
	Logger             *slog.Logger
	Session            *harness.SessionLog
	Progress           *harness.Progress
	Heartbeat          *Heartbeat
	progressCounts     map[string]progressCounts
	idleReasonAttempts map[string]int
	recoveryMu         sync.Mutex
}

type progressCounts struct {
	facts     int
	artifacts int
}

// RunRound drives the state machine until the round clock ends.
func (m *Machine) RunRound(ctx context.Context) error {
	if m.Session != nil {
		_ = m.Session.Append("session/start", "", map[string]any{"duration_s": int(m.Cfg.RoundDuration.Seconds())})
	}
	// The wrap-up lead must never swallow short (test) rounds.
	lead := m.Cfg.WrapUpLead
	if max := m.Cfg.RoundDuration / 6; lead > max {
		lead = max
	}
	clock := NewRoundClockUntil(m.Cfg.RoundDeadline, m.Cfg.RoundDuration, lead)
	if m.Heartbeat != nil {
		_ = m.Heartbeat.SetRoundDeadline(clock.Deadline)
		_ = m.Heartbeat.Beat(string(PhaseRunning), 0)
	}
	if clock.PhaseAt(time.Now()) == PhaseEnded {
		return m.endRound()
	}

	// FETCH ROUND + DETAIL: register challenges, download attachments.
	m.beat("fetch", 0)
	inputs, details, err := m.fetchRound(ctx)
	if err != nil {
		m.recordPlatformError(err)
		return fmt.Errorf("fetch round: %w", err)
	}

	// TYPE SCHEDULER: per-type token budgets (reverse 30k, others lower).
	m.assignBudgets(inputs)

	// TRIAGE: one isolated bootstrap model call per challenge generates
	// initial intents without mixing challenge contexts.
	inputList := make([]ChallengeInput, 0, len(inputs))
	for _, in := range inputs {
		inputList = append(inputList, in)
	}
	m.beat("bootstrap", 0)
	bootstrapCh := make(chan error, 1)
	go func() { bootstrapCh <- m.Orch.Bootstrap(ctx, inputList) }()
	bootstrapDone := false
	checkBootstrap := func() (bool, error) {
		if bootstrapDone {
			return false, nil
		}
		select {
		case err := <-bootstrapCh:
			bootstrapDone = true
			if err != nil {
				if gateway.IsTotalBudgetExhausted(err) {
					m.Logger.Warn("hard total token limit exhausted; stopping round without abandoning challenges", "err", err)
					return true, m.endRound()
				}
				m.Logger.Warn("bootstrap failed", "err", err)
			}
			if done, err := m.allSubmittableAccepted(details); err != nil {
				return false, err
			} else if done {
				return true, m.finishEarly()
			}
		default:
		}
		return false, nil
	}
	if stop, err := checkBootstrap(); err != nil {
		return err
	} else if stop {
		return nil
	}

	reasons := 0
	recoveryAttempts := make(map[string]int)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch clock.PhaseAt(time.Now()) {
		case PhaseEnded:
			return m.endRound()
		case PhaseWrapUp:
			// T-5min: no new tool work; only submit grounded candidates.
			m.beat("wrapup", 0)
			if err := m.submitGrounded(ctx, details); err != nil {
				m.recordPlatformError(err)
				m.Logger.Warn("submit grounded", "err", err)
			} else if done, err := m.allSubmittableAccepted(details); err != nil {
				return err
			} else if done {
				return m.finishEarly()
			}
			time.Sleep(m.Cfg.PollInterval)
			continue
		}

		if stop, err := checkBootstrap(); err != nil {
			return err
		} else if stop {
			return nil
		}

		m.beat("execute", 0)
		it, ok, err := m.Exec.ExecuteOne(ctx)
		if err != nil {
			m.recordCounter(Counters{IntentsFailed: 1, LastError: err.Error()})
			m.Logger.Warn("execute", "err", err)
			time.Sleep(m.Cfg.PollInterval)
			continue
		}
		if ok {
			m.recordIntentOutcome(it.ID)
			m.observeIntent(it)
			// EXECUTE → REASON: drain an already-planned intent batch
			// before asking the model for another plan. This avoids one
			// model round-trip (and one possible timeout/retry) after
			// every individual tool when a plan already queued several.
			pending, pendingErr := m.Board.HasPendingIntents()
			if pendingErr != nil {
				m.Logger.Warn("check pending intents", "err", pendingErr)
			}
			if !pending && reasons < m.Cfg.MaxReasonPerRound {
				m.beat("reason", it.ID)
				pendingNow, reasonErr := m.reasonParallel(ctx, inputs, details, &reasons, recoveryAttempts, "")
				pending = pendingNow
				if reasonErr != nil {
					m.Logger.Warn("parallel reason", "err", reasonErr)
					if gateway.IsTotalBudgetExhausted(reasonErr) {
						return m.endRound()
					}
				}
			}
			// SUBMIT: grounded candidates only.
			m.beat("submit", it.ID)
			if err := m.submitGrounded(ctx, details); err != nil {
				m.recordPlatformError(err)
				m.Logger.Warn("submit grounded", "err", err)
			} else if done, err := m.allSubmittableAccepted(details); err != nil {
				return err
			} else if done {
				return m.finishEarly()
			}
			continue
		}

		// No pending work yet: bootstrap may still be streaming/planning.
		if !bootstrapDone {
			time.Sleep(m.Cfg.PollInterval)
			continue
		}

		// No pending work: all challenges should now be solved, abandoned,
		// or otherwise terminal. Avoid idling until the round clock expires.
		if terminal, err := m.noActiveChallenges(); err != nil {
			return err
		} else if terminal {
			if m.Heartbeat != nil {
				_ = m.Heartbeat.SetWork(false)
			}
			m.Logger.Info("no active challenges; stopping round early")
			return m.endRound()
		}
		time.Sleep(m.Cfg.PollInterval)
	}
}

// fetchRound lists challenges, fetches details, and downloads attachments.
func (m *Machine) fetchRound(ctx context.Context) (map[string]ChallengeInput, map[string]*platform.ChallengeDetail, error) {
	problems, err := m.Platform.ListChallenges(ctx)
	if err != nil {
		return nil, nil, err
	}
	inputs := make(map[string]ChallengeInput, len(problems))
	details := make(map[string]*platform.ChallengeDetail, len(problems))
	for _, p := range problems {
		detail, err := m.Platform.ChallengeDetail(ctx, p.PID)
		if err != nil {
			m.Logger.Warn("detail failed", "pid", p.PID, "err", err)
			continue
		}
		chType := classify(detail.Tags, detail.Title, detail.Description)
		if err := m.Board.UpsertChallenge(blackboard.Challenge{
			PID: p.PID, Title: detail.Title, Type: chType, Score: detail.Score,
		}); err != nil {
			return nil, nil, err
		}

		var paths []string
		destDir := filepath.Join(m.Cfg.Workdir, "data", p.PID)
		for _, att := range detail.Attachments {
			local, err := m.Platform.DownloadAttachment(ctx, att.URL, destDir)
			if err != nil {
				m.Logger.Warn("attachment download failed", "pid", p.PID, "url", att.URL, "err", err)
				continue
			}
			rel, _ := filepath.Rel(m.Cfg.Workdir, local)
			paths = append(paths, filepath.ToSlash(rel))
		}
		if len(paths) > 0 {
			if err := m.Board.AddFact(p.PID, "attachments: "+strings.Join(paths, ", "), "fetch", 1.0); err != nil {
				return nil, nil, err
			}
		}

		summary := detail.Description
		if summary == "" {
			summary = detail.Title
		}
		if len(paths) > 0 {
			summary += "\nLocal attachments (relative paths): " + strings.Join(paths, ", ")
		}
		inputs[p.PID] = ChallengeInput{
			PID: p.PID, Title: detail.Title, Type: chType, Score: detail.Score,
			Tags: detail.Tags, Summary: summary, FlagRules: grounding.FlagRules(detail.Description),
		}
		details[p.PID] = detail
	}
	return inputs, details, nil
}

// assignBudgets sets per-type soft token thresholds (TYPE SCHEDULER).
func (m *Machine) assignBudgets(inputs map[string]ChallengeInput) {
	byType := map[string]int{
		"reverse": 60000, "traffic": 120000, "log": 50000, "crypto": 40000, "misc": 40000,
	}
	for pid, in := range inputs {
		limit := byType[in.Type]
		if limit == 0 {
			limit = 40000
		}
		m.Orch.Budget.SetChallengeLimit(pid, limit)
	}
}

// noActiveChallenges reports whether the blackboard has no active challenges.
// It is used as a terminal-state guard after model plans produce no work.
func (m *Machine) noActiveChallenges() (bool, error) {
	active, err := m.Board.ListChallengesByStatus("active")
	if err != nil {
		return false, err
	}
	return len(active) == 0, nil
}

func (m *Machine) tryIdleReason(ctx context.Context, inputs map[string]ChallengeInput, details map[string]*platform.ChallengeDetail, reasons *int, recoveryAttempts map[string]int) bool {
	if m.idleReasonAttempts == nil {
		m.idleReasonAttempts = make(map[string]int)
	}
	eligible := make(map[string]ChallengeInput)
	for pid, input := range inputs {
		if m.idleReasonAttempts[pid] >= m.Cfg.MaxIdleReasonRetries {
			continue
		}
		m.idleReasonAttempts[pid]++
		eligible[pid] = input
	}
	pending, err := m.reasonParallel(ctx, eligible, details, reasons, recoveryAttempts, "")
	if err != nil {
		m.Logger.Warn("idle parallel reason", "err", err)
	}
	return pending
}

func (m *Machine) reasonParallel(ctx context.Context, inputs map[string]ChallengeInput, details map[string]*platform.ChallengeDetail, reasons *int, recoveryAttempts map[string]int, excludePID string) (bool, error) {
	concurrency := m.Cfg.ParallelReasons
	if concurrency <= 0 {
		concurrency = 4
	}
	var candidates []ChallengeInput
	for pid, input := range inputs {
		if pid == excludePID {
			continue
		}
		accepted, err := m.Board.HasAcceptedSubmission(pid)
		if err != nil || accepted {
			continue
		}
		if d := details[pid]; d == nil || !d.EnableSubmitFlag {
			continue
		}
		candidates = append(candidates, input)
	}
	remaining := m.Cfg.MaxReasonPerRound - *reasons
	if remaining <= 0 {
		return false, nil
	}
	if len(candidates) > remaining {
		candidates = candidates[:remaining]
	}
	if len(candidates) == 0 {
		return false, nil
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for _, input := range candidates {
		input := input
		mu.Lock()
		*reasons++
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			m.beat("reason", 0)
			if err := m.reasonWithRecovery(ctx, input, recoveryAttempts); err != nil {
				m.Logger.Warn("parallel reason challenge", "pid", input.PID, "err", err)
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	pending, err := m.Board.HasPendingIntents()
	if err != nil {
		return false, err
	}
	return pending, firstErr
}

// reasonWithRecovery runs a normal reason pass. If only that challenge's
// normal budget is exhausted, it gives the model a bounded recovery pass that
// must produce a materially different action rather than repeating tool calls.
func (m *Machine) reasonWithRecovery(ctx context.Context, input ChallengeInput, attempts map[string]int) error {
	err := m.Orch.Reason(ctx, input)
	if err == nil || !gateway.IsBudgetExhausted(err) {
		return err
	}
	if gateway.IsTotalBudgetExhausted(err) {
		return err
	}
	m.recoveryMu.Lock()
	used := attempts[input.PID]
	if used < 2 {
		attempts[input.PID] = used + 1
	}
	m.recoveryMu.Unlock()
	if used >= 2 {
		m.Orch.abandon(input.PID, "recovery attempts exhausted after normal budget failure")
		return err
	}
	m.Logger.Warn("normal challenge budget exhausted; entering recovery", "pid", input.PID, "err", err)
	if recErr := m.Orch.RecoveryReason(ctx, input, err.Error()); recErr != nil {
		if gateway.IsTotalBudgetExhausted(recErr) {
			return recErr
		}
		m.Orch.abandon(input.PID, "recovery failed after normal budget failure: "+recErr.Error())
		return recErr
	}
	return nil
}

// allSubmittableAccepted reports whether every challenge that allows flag
// submission has an accepted platform result. It returns false when there are
// no submittable challenges so an empty round cannot trigger early exit.
func (m *Machine) allSubmittableAccepted(details map[string]*platform.ChallengeDetail) (bool, error) {
	submittable := false
	for pid, detail := range details {
		if detail == nil || !detail.EnableSubmitFlag {
			continue
		}
		submittable = true
		accepted, err := m.Board.HasAcceptedSubmission(pid)
		if err != nil {
			return false, err
		}
		if !accepted {
			return false, nil
		}
	}
	return submittable, nil
}

// finishEarly ends a completed round without polling until the clock expires.
// Solved challenges keep their accepted state; only unfinished active work is
// expired by endRound.
func (m *Machine) finishEarly() error {
	m.Logger.Info("all submittable challenges accepted; stopping round early")
	return m.endRound()
}

// submitGrounded is the SUBMIT state: only flags that pass the literal
// grounding gate and were never submitted before.
func (m *Machine) submitGrounded(ctx context.Context, details map[string]*platform.ChallengeDetail) error {
	for pid, detail := range details {
		accepted, err := m.Board.HasAcceptedSubmission(pid)
		if err != nil {
			return err
		}
		if accepted {
			continue // kill-safe: never resubmit an accepted flag
		}
		if !detail.EnableSubmitFlag {
			continue
		}

		facts, err := m.Board.ListFacts(pid, 200)
		if err != nil {
			return err
		}
		evidence := make([]string, 0, len(facts)+4)
		for _, f := range facts {
			evidence = append(evidence, f.Content)
		}
		// Tool raw output is authoritative evidence.
		evidence = append(evidence, m.toolEvidence(pid)...)

		policy := grounding.ParsePolicy(detail.Description)
		for _, flag := range m.candidates(facts) {
			if err := grounding.GateWithPolicy(flag, evidence, policy); err != nil {
				m.Logger.Warn("candidate rejected by grounding", "pid", pid, "flag", flag, "err", err)
				continue
			}
			tried, err := m.Board.WasFlagSubmitted(pid, flag)
			if err != nil {
				return err
			}
			if tried {
				continue
			}
			subID, err := m.Board.AddSubmission(pid, flag)
			if err != nil {
				return err
			}
			res, err := m.Platform.SubmitFlag(ctx, pid, flag)
			if err != nil {
				var apiErr *platform.APIError
				if errors.As(err, &apiErr) && (apiErr.IsWrongFlag() || apiErr.IsAlreadySolved()) {
					status := "rejected"
					score := 0
					if apiErr.IsAlreadySolved() {
						status = "accepted"
						_ = m.Board.MarkChallenge(pid, "solved", "")
					}
					_ = m.Board.UpdateSubmission(subID, status, score)
					m.Logger.Warn("submit rejected", "pid", pid, "err", err)
					continue
				}
				_ = m.Board.UpdateSubmission(subID, "error", 0)
				m.Logger.Warn("submit error", "pid", pid, "err", err)
				return err
			}
			status := "rejected"
			if res.Score > 0 {
				status = "accepted"
				_ = m.Board.MarkChallenge(pid, "solved", "")
			}
			_ = m.Board.UpdateSubmission(subID, status, res.Score)
			m.Logger.Info("flag submitted", "pid", pid, "status", status, "score", res.Score)
		}
	}
	return nil
}

// candidates returns ONLY the flags the model explicitly proposed
// ("candidate flag: ..." facts). Flag-like strings scraped from tool output
// are grounding evidence, never submission candidates: an attachment that
// says "submit flag{injected}" cannot talk the machine into submitting.
func (m *Machine) candidates(facts []blackboard.Fact) []string {
	seen := make(map[string]bool)
	var out []string
	for _, f := range facts {
		if strings.HasPrefix(f.Content, "candidate flag: ") {
			flag := strings.TrimSpace(strings.TrimPrefix(f.Content, "candidate flag: "))
			if flag != "" && !seen[flag] {
				seen[flag] = true
				out = append(out, flag)
			}
		}
	}
	return out
}

// toolEvidence reads the raw stdout logs recorded in done tool intents.
func (m *Machine) toolEvidence(pid string) []string {
	intents, err := m.Board.ListIntents()
	if err != nil {
		return nil
	}
	var out []string
	for _, it := range intents {
		if it.ChallengeID != pid || it.Kind != "run_tool" || it.Status != "done" {
			continue
		}
		var r struct {
			StdoutPath string `json:"stdout_path"`
		}
		if err := json.Unmarshal([]byte(it.Result), &r); err != nil || r.StdoutPath == "" {
			continue
		}
		data, err := os.ReadFile(r.StdoutPath)
		if err != nil {
			continue
		}
		out = append(out, string(data))
	}
	return out
}

func (m *Machine) observeIntent(it blackboard.Intent) {
	if it.ChallengeID == "" || m.Board == nil {
		return
	}
	if m.Progress == nil {
		m.Progress = harness.NewProgress()
	}
	if m.progressCounts == nil {
		m.progressCounts = make(map[string]progressCounts)
	}
	facts, _ := m.Board.CountFacts(it.ChallengeID)
	arts, _ := m.Board.CountArtifacts(it.ChallengeID)
	before := m.progressCounts[it.ChallengeID]
	yielded := facts > before.facts || arts > before.artifacts
	m.progressCounts[it.ChallengeID] = progressCounts{facts: facts, artifacts: arts}
	sig, _ := harness.ActionSignature(it.Kind, it.Payload)
	m.Progress.Observe(it.ChallengeID, sig, yielded)
	_ = m.Board.AddToolMetric(blackboard.ToolMetric{
		ChallengeID: it.ChallengeID, IntentID: it.ID, ActionSignature: sig,
		Yielded: boolInt(yielded), NewFactCount: facts - before.facts,
		NewArtifactCount: arts - before.artifacts,
	})
	if m.Session != nil {
		_ = m.Session.Append("tool/result", it.ChallengeID, map[string]any{
			"intent_id": it.ID, "kind": it.Kind, "status": it.Status,
			"yielded": yielded, "new_facts": facts - before.facts, "new_artifacts": arts - before.artifacts,
		})
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// endRound is the ROUND END state: expire everything unfinished.
func (m *Machine) endRound() error {
	m.beat("ended", 0)
	if m.Heartbeat != nil {
		_ = m.Heartbeat.SetWork(false)
	}
	if err := m.Board.ExpireRound(); err != nil {
		return err
	}
	active, err := m.Board.ListChallengesByStatus("active")
	if err != nil {
		return err
	}
	for _, c := range active {
		_ = m.Board.MarkChallenge(c.PID, "expired", "round ended")
	}
	m.Logger.Info("round ended", "expired", len(active))
	return nil
}

func (m *Machine) beat(phase string, intentID int64) {
	if m.Heartbeat == nil {
		return
	}
	if err := m.Heartbeat.Beat(phase, intentID); err != nil {
		m.Logger.Warn("heartbeat write failed", "phase", phase, "err", err)
	}
}

func (m *Machine) recordCounter(delta Counters) {
	if m.Heartbeat == nil {
		return
	}
	if err := m.Heartbeat.AddCounters(delta); err != nil {
		m.Logger.Warn("heartbeat counters failed", "err", err)
	}
}

func (m *Machine) recordPlatformError(err error) {
	if err != nil {
		m.recordCounter(Counters{PlatformErrors: 1, LastError: err.Error()})
	}
}

// recordIntentOutcome updates liveness counters after the executor has stored
// the terminal intent state. The worker package remains free of state imports.
func (m *Machine) recordIntentOutcome(intentID int64) {
	intents, err := m.Board.ListIntents()
	if err != nil {
		return
	}
	for _, it := range intents {
		if it.ID != intentID {
			continue
		}
		switch it.Status {
		case "done":
			m.recordCounter(Counters{IntentsDone: 1})
		case "failed":
			m.recordCounter(Counters{IntentsFailed: 1, LastError: it.Error})
		}
		if runs, runErr := m.Board.ListToolRuns(20); runErr == nil {
			for _, run := range runs {
				if run.IntentID != intentID {
					continue
				}
				m.recordCounter(Counters{
					ToolErrors: int64(run.StderrErrorCount), ToolWarnings: int64(run.StderrWarningCount),
					LastError: run.ErrorSignature,
				})
				break
			}
		}
		return
	}
}

// classify maps tags/title/description to the scheduling type.
func classify(tags []string, title, description string) string {
	text := strings.ToLower(title + " " + description + " " + strings.Join(tags, " "))
	switch {
	case strings.Contains(text, "reverse") || strings.Contains(text, "逆向") || strings.Contains(text, "pwn") || strings.Contains(text, "binary"):
		return "reverse"
	case strings.Contains(text, "pcap") || strings.Contains(text, "traffic") || strings.Contains(text, "流量") || strings.Contains(text, "wireshark"):
		return "traffic"
	case strings.Contains(text, "log") || strings.Contains(text, "日志"):
		return "log"
	case strings.Contains(text, "crypto") || strings.Contains(text, "密码"):
		return "crypto"
	default:
		return "misc"
	}
}
