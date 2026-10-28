// Machine: the full round state machine —
// FETCH ROUND → DETAIL → TRIAGE (bootstrap) → EXECUTE → REASON → SUBMIT →
// ROUND END / EXPIRED, with kill-safe SQLite recovery and flag grounding.
package state

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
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

// SubmissionProvider is the narrow submission seam. Machine defaults to its
// PlatformClient but callers may inject a different provider.
type SubmissionProvider interface {
	SubmitFlag(ctx context.Context, pid, flag string) (*platform.SubmitResult, error)
}

// MachineConfig configures the round machine.
type MachineConfig struct {
	Workdir                   string
	RoundDuration             time.Duration
	RoundDeadline             time.Time
	WrapUpLead                time.Duration
	PollInterval              time.Duration
	MaxReasonPerRound         int
	MaxIdleReasonRetries      int
	ParallelReasons           int
	ParallelTools             int
	WaitForChallenges         bool
	ChallengePollInterval     time.Duration
	ChallengeWaitTimeout      time.Duration
	ChallengeRefreshInterval  time.Duration
	ExpectedChallenges        int
	ChallengeConfirmPolls     int
	ChallengeMaxPolls         int
	ChallengeCooldownInterval time.Duration
	ChallengeArmPolicy        string
	GlobalFlagFormat          string
	FlagReplayMode            string
	FlagReplayTimeout         time.Duration
	AsyncAudit                bool
}

// Machine runs one full round. All state lives in SQLite, so a kill -9 just
// means starting a new Machine with the same database: challenges, intents,
// facts, tool runs, and the submission ledger survive.
type Machine struct {
	Platform            PlatformClient
	Submitter           SubmissionProvider
	Board               *blackboard.Blackboard
	Orch                *Orchestrator
	Exec                *worker.Executor
	Cfg                 MachineConfig
	Logger              *slog.Logger
	Session             *harness.SessionLog
	Progress            *harness.Progress
	Heartbeat           *Heartbeat
	Replay              ReplayProvider
	auditWG             sync.WaitGroup
	progressCounts      map[string]progressCounts
	idleReasonAttempts  map[string]int
	rejectedCandidates  map[string]bool
	recoveryMu          sync.Mutex
	lastFetchStats      roundFetchStats
	challengeConfirms   int
	listFingerprint     string
	baselineFingerprint string
	stableLists         int
	challengePolls      int
}

type progressCounts struct {
	facts     int
	artifacts int
}

type roundFetchStats struct {
	listed             int
	detailed           int
	detailFailures     int
	attachmentTotal    int
	attachmentFailures int
}

func (s roundFetchStats) complete() bool {
	return s.listed > 0 && s.detailed == s.listed && s.detailFailures == 0 && s.attachmentFailures == 0
}

// RunRound drives the state machine until the round clock ends.
func (m *Machine) RunRound(ctx context.Context) error {
	if m.Session != nil {
		_ = m.Session.Append("session/start", "", map[string]any{"duration_s": int(m.Cfg.RoundDuration.Seconds())})
		_ = m.Session.Append("turn/start", "", map[string]any{
			"round_deadline": m.Cfg.RoundDeadline.Format(time.RFC3339Nano),
			"workdir":        m.Cfg.Workdir,
		})
		defer func() {
			_ = m.Session.Append("turn/stopping", "", map[string]any{"reason": "round loop returned"})
		}()
	}
	defer m.auditWG.Wait()
	if m.Cfg.WaitForChallenges {
		armed, err := m.waitForInitialChallenges(ctx)
		if err != nil {
			return err
		}
		if !armed {
			return m.endRound()
		}
	}
	if m.Cfg.RoundDeadline.IsZero() {
		m.Cfg.RoundDeadline = time.Now().Add(m.Cfg.RoundDuration)
		if m.Heartbeat != nil {
			_ = m.Heartbeat.SetRoundDeadline(m.Cfg.RoundDeadline)
		}
	}
	// The wrap-up lead must never swallow short (test) rounds.
	lead := m.Cfg.WrapUpLead
	if max := m.Cfg.RoundDuration / 6; lead > max {
		lead = max
	}
	clock := NewRoundClockUntil(m.Cfg.RoundDeadline, m.Cfg.RoundDuration, lead)
	if m.Heartbeat != nil {
		_ = m.Heartbeat.SetRoundDeadline(clock.Deadline)
		_ = m.Heartbeat.SetWork(true)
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
	m.observeChallengeFetch(m.lastFetchStats, true)
	refreshDone := m.challengeDiscoveryComplete()
	lastChallengeRefresh := time.Now()

	if done, err := m.allSubmittableAccepted(details); err != nil {
		return err
	} else if done {
		return m.finishEarly()
	}

	// TRIAGE: one isolated bootstrap model call per challenge generates
	// initial intents without mixing challenge contexts.
	inputList := make([]ChallengeInput, 0, len(inputs))
	for _, in := range inputs {
		if in.AlreadySolved {
			continue
		}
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
			if err := sleepCtx(ctx, m.Cfg.PollInterval); err != nil {
				return err
			}
			continue
		}

		if stop, err := checkBootstrap(); err != nil {
			return err
		} else if stop {
			return nil
		}
		if !refreshDone {
			if _, err := m.refreshChallenges(ctx, inputs, details, &lastChallengeRefresh); err != nil {
				m.Logger.Warn("refresh challenges", "err", err)
			}
			refreshDone = m.challengeDiscoveryComplete()
			if refreshDone {
				m.Logger.Info("challenge discovery complete; stopping refresh polling",
					"expected", m.Cfg.ExpectedChallenges,
					"confirmations", m.challengeConfirms)
			}
		}

		m.beat("execute", 0)
		executed, execErr := m.executeAvailable(ctx)
		if execErr != nil {
			m.recordCounter(Counters{IntentsFailed: 1, LastError: execErr.Error()})
			m.Logger.Warn("execute", "err", execErr)
			if len(executed) == 0 {
				if err := sleepCtx(ctx, m.Cfg.PollInterval); err != nil {
					return err
				}
				continue
			}
		}
		if len(executed) > 0 {
			for _, it := range executed {
				m.recordIntentOutcome(it.ID)
				m.observeIntent(it)
			}
			// SUBMIT-FIRST: if a candidate was already persisted before or by
			// this intent, try grounding it before paying for another model call.
			m.beat("submit", executed[len(executed)-1].ID)
			if err := m.submitGrounded(ctx, details); err != nil {
				m.recordPlatformError(err)
				m.Logger.Warn("submit grounded before reason", "err", err)
			} else if done, err := m.allSubmittableAccepted(details); err != nil {
				return err
			} else if done {
				return m.finishEarly()
			}

			// EXECUTE → REASON: drain an already-planned intent batch
			// before asking the model for another plan. This avoids one
			// model round-trip (and one possible timeout/retry) after
			// every individual tool when a plan already queued several.
			pending, pendingErr := m.Board.HasPendingIntents()
			if pendingErr != nil {
				m.Logger.Warn("check pending intents", "err", pendingErr)
			}
			if !pending && reasons < m.Cfg.MaxReasonPerRound {
				m.beat("reason", executed[len(executed)-1].ID)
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
			m.beat("submit", executed[len(executed)-1].ID)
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
			if err := sleepCtx(ctx, m.Cfg.PollInterval); err != nil {
				return err
			}
			continue
		}

		// A candidate may have been persisted by a continue-only plan. Try it
		// before spending another model call on idle reasoning.
		m.beat("submit", 0)
		if err := m.submitGrounded(ctx, details); err != nil {
			m.recordPlatformError(err)
			m.Logger.Warn("submit grounded while idle", "err", err)
		} else if done, err := m.allSubmittableAccepted(details); err != nil {
			return err
		} else if done {
			return m.finishEarly()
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
		m.beat("idle-reason", 0)
		idlePending, err := m.tryIdleReason(ctx, inputs, details, &reasons, recoveryAttempts)
		if err != nil {
			m.Logger.Warn("idle reason", "err", err)
			if gateway.IsTotalBudgetExhausted(err) {
				return m.endRound()
			}
		}
		if idlePending {
			continue
		}
		if err := sleepCtx(ctx, m.Cfg.PollInterval); err != nil {
			return err
		}
	}
}

// waitForInitialChallenges observes the list until the configured arm policy
// accepts the current challenge set. The default auto policy accepts a stable
// list; on_change additionally requires it to differ from the first list seen,
// which handles debug periods that keep returning the previous round.
func (m *Machine) waitForInitialChallenges(ctx context.Context) (bool, error) {
	interval := m.Cfg.ChallengePollInterval
	if interval <= 0 {
		interval = 10 * time.Second
	}
	cooldown := m.Cfg.ChallengeCooldownInterval
	if cooldown <= 0 {
		cooldown = 5 * time.Minute
	}
	waitDeadline := m.Cfg.RoundDeadline
	if waitDeadline.IsZero() && m.Cfg.ChallengeWaitTimeout > 0 {
		waitDeadline = time.Now().Add(m.Cfg.ChallengeWaitTimeout)
	}
	backoff := interval
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		problems, err := m.Platform.ListChallenges(ctx)
		if err == nil {
			m.challengePolls++
			fingerprint := challengeListFingerprint(problems)
			if m.baselineFingerprint == "" && len(problems) > 0 {
				m.baselineFingerprint = fingerprint
			}
			switch {
			case len(problems) == 0:
				m.stableLists = 0
				m.listFingerprint = ""
			case fingerprint == m.listFingerprint:
				m.stableLists++
			default:
				m.stableLists = 1
				m.listFingerprint = fingerprint
			}
			if m.readyToArm(len(problems)) {
				return m.armInitialRound(problems)
			}
		}
		if m.Heartbeat != nil {
			_ = m.Heartbeat.SetWork(false)
			_ = m.Heartbeat.Beat("waiting_challenges", 0)
		}
		if err != nil {
			m.Logger.Warn("waiting for challenges", "err", err, "backoff", backoff)
			backoff *= 2
			if backoff > time.Minute {
				backoff = time.Minute
			}
		} else {
			backoff = interval
			if cooldown > backoff && m.maxPollsReached() {
				backoff = cooldown
			}
			m.Logger.Info("waiting for current challenge set",
				"backoff", backoff, "polls", m.challengePolls,
				"stable", m.stableLists, "fingerprint", shortFingerprint(m.listFingerprint))
		}
		if !waitDeadline.IsZero() && !time.Now().Before(waitDeadline) {
			m.Logger.Warn("challenge wait deadline reached without an accepted challenge set", "deadline", waitDeadline)
			return false, nil
		}
		if err := sleepCtx(ctx, backoff); err != nil {
			return false, err
		}
	}
}

func (m *Machine) readyToArm(problemCount int) bool {
	if problemCount == 0 || m.listFingerprint == "" || m.maxPollsReached() {
		return false
	}
	if m.armPolicy() == "first_nonempty" {
		return true
	}
	if m.armPolicy() == "on_change" {
		return m.baselineFingerprint != "" && m.listFingerprint != m.baselineFingerprint && m.stableLists >= m.requiredListConfirms()
	}
	return m.stableLists >= m.requiredListConfirms()
}

func (m *Machine) armPolicy() string {
	switch strings.ToLower(strings.TrimSpace(m.Cfg.ChallengeArmPolicy)) {
	case "on_change":
		return "on_change"
	case "first_nonempty":
		return "first_nonempty"
	default:
		return "auto"
	}
}

func (m *Machine) requiredListConfirms() int {
	if m.Cfg.ChallengeConfirmPolls > 0 {
		return m.Cfg.ChallengeConfirmPolls
	}
	return 2
}

func (m *Machine) maxPollsReached() bool {
	return m.Cfg.ChallengeMaxPolls > 0 && m.challengePolls >= m.Cfg.ChallengeMaxPolls
}

func (m *Machine) armInitialRound(problems []platform.Problem) (bool, error) {
	if m.Cfg.RoundDeadline.IsZero() {
		m.Cfg.RoundDeadline = time.Now().Add(m.Cfg.RoundDuration)
	}
	if m.Heartbeat != nil {
		_ = m.Heartbeat.SetRoundDeadline(m.Cfg.RoundDeadline)
		_ = m.Heartbeat.SetWork(true)
		_ = m.Heartbeat.Beat(string(PhaseRunning), 0)
	}
	m.Logger.Info("challenge set confirmed; round armed",
		"challenges", len(problems), "stable", m.stableLists,
		"polls", m.challengePolls, "fingerprint", shortFingerprint(m.listFingerprint),
		"deadline", m.Cfg.RoundDeadline.Format(time.RFC3339Nano))
	if m.Session != nil {
		_ = m.Session.Append("round/armed", "", map[string]any{
			"challenges": len(problems), "stable": m.stableLists,
			"polls": m.challengePolls, "fingerprint": m.listFingerprint,
			"deadline": m.Cfg.RoundDeadline.Format(time.RFC3339Nano),
		})
	}
	return true, nil
}

func challengeListFingerprint(problems []platform.Problem) string {
	items := make([]string, 0, len(problems))
	for _, p := range problems {
		tags := append([]string(nil), p.Tags...)
		sort.Strings(tags)
		items = append(items, fmt.Sprintf("%s|%d|%s|%v", p.PID, p.Score, p.Title, tags))
	}
	sort.Strings(items)
	sum := sha256.Sum256([]byte(strings.Join(items, "\n")))
	return hex.EncodeToString(sum[:])
}

func shortFingerprint(value string) string {
	if len(value) <= 12 {
		return value
	}
	return value[:12]
}

func (m *Machine) challengeRefreshInterval() time.Duration {
	if m.Cfg.ChallengeRefreshInterval > 0 {
		return m.Cfg.ChallengeRefreshInterval
	}
	return 60 * time.Second
}

func (m *Machine) observeChallengeFetch(stats roundFetchStats, ok bool) {
	expected := m.Cfg.ExpectedChallenges
	if expected <= 0 {
		m.challengeConfirms = 0
		return
	}
	if !ok || stats.listed < expected || !stats.complete() {
		m.challengeConfirms = 0
		return
	}
	m.challengeConfirms++
}

func (m *Machine) challengeDiscoveryComplete() bool {
	needed := m.Cfg.ChallengeConfirmPolls
	if needed <= 0 {
		needed = 2
	}
	return m.Cfg.ExpectedChallenges > 0 && m.challengeConfirms >= needed
}

// refreshChallenges discovers late-published challenges and stops polling after
// two complete observations of at least the expected challenge count.
func (m *Machine) refreshChallenges(ctx context.Context, inputs map[string]ChallengeInput, details map[string]*platform.ChallengeDetail, lastRefresh *time.Time) (bool, error) {
	interval := m.challengeRefreshInterval()
	now := time.Now()
	if lastRefresh != nil && !lastRefresh.IsZero() && now.Sub(*lastRefresh) < interval {
		return false, nil
	}
	if lastRefresh != nil {
		*lastRefresh = now
	}
	freshInputs, freshDetails, err := m.fetchRound(ctx)
	if err != nil {
		m.observeChallengeFetch(roundFetchStats{}, false)
		return false, err
	}
	m.observeChallengeFetch(m.lastFetchStats, true)
	var added []ChallengeInput
	for pid, input := range freshInputs {
		if _, ok := inputs[pid]; !ok && !input.AlreadySolved {
			added = append(added, input)
		}
		inputs[pid] = input
		details[pid] = freshDetails[pid]
	}
	m.assignBudgets(inputs)
	if len(added) == 0 {
		return false, nil
	}
	sort.Slice(added, func(i, j int) bool { return added[i].PID < added[j].PID })
	m.Logger.Info("new challenges discovered", "count", len(added))
	m.beat("bootstrap", 0)
	if err := m.Orch.Bootstrap(ctx, added); err != nil {
		m.Logger.Warn("bootstrap discovered challenges", "err", err)
	}
	return true, nil
}

func (m *Machine) executeAvailable(ctx context.Context) ([]blackboard.Intent, error) {
	limit := m.Cfg.ParallelTools
	if limit <= 1 {
		it, ok, err := m.Exec.ExecuteOne(ctx)
		if err != nil || !ok {
			return nil, err
		}
		return []blackboard.Intent{it}, nil
	}
	type result struct {
		intent blackboard.Intent
		ok     bool
		err    error
	}
	results := make(chan result, limit)
	for i := 0; i < limit; i++ {
		go func() {
			it, ok, err := m.Exec.ExecuteOne(ctx)
			results <- result{intent: it, ok: ok, err: err}
		}()
	}
	var executed []blackboard.Intent
	var firstErr error
	for i := 0; i < limit; i++ {
		res := <-results
		if res.err != nil && firstErr == nil {
			firstErr = res.err
		}
		if res.ok {
			executed = append(executed, res.intent)
		}
	}
	return executed, firstErr
}

// fetchRound lists challenges, fetches details, and downloads attachments.
func (m *Machine) fetchRound(ctx context.Context) (map[string]ChallengeInput, map[string]*platform.ChallengeDetail, error) {
	m.lastFetchStats = roundFetchStats{}
	problems, err := m.Platform.ListChallenges(ctx)
	if err != nil {
		return nil, nil, err
	}
	stats := roundFetchStats{listed: len(problems)}
	inputs := make(map[string]ChallengeInput, len(problems))
	details := make(map[string]*platform.ChallengeDetail, len(problems))
	for _, p := range problems {
		detail, err := m.Platform.ChallengeDetail(ctx, p.PID)
		if err != nil {
			stats.detailFailures++
			m.Logger.Warn("detail failed", "pid", p.PID, "err", err)
			labels := classifyLabels(p.Tags, p.Title, "")
			input := ChallengeInput{
				PID: p.PID, Title: p.Title, Type: labels.Primary, Score: p.Score,
				Tags: p.Tags, Summary: p.Title,
			}
			if err := m.Board.UpsertChallenge(challengeRecord(input)); err != nil {
				return nil, nil, err
			}
			if err := m.Board.MarkChallenge(p.PID, "detail_failed", err.Error()); err != nil {
				return nil, nil, err
			}
			if m.Session != nil {
				_ = m.Session.Append("challenge/detail_failed", p.PID, map[string]any{"error": err.Error()})
			}
			continue
		}
		labels := classifyLabels(detail.Tags, detail.Title, detail.Description)
		chType := labels.Primary

		var paths []string
		destDir := filepath.Join(m.Cfg.Workdir, "data", p.PID)
		for _, att := range detail.Attachments {
			stats.attachmentTotal++
			local, err := m.Platform.DownloadAttachment(ctx, att.URL, destDir)
			if err != nil {
				stats.attachmentFailures++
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
		input := ChallengeInput{
			PID: p.PID, Title: detail.Title, Type: chType, Score: detail.Score,
			Tags: detail.Tags, SecondaryTypes: labels.Secondary, TypeConfidence: labels.Confidence,
			Summary: summary, FlagRules: grounding.FlagRulesForChallenge(detail.Description, m.Cfg.GlobalFlagFormat),
			AlreadySolved: p.AlreadySolved || detail.AlreadySolved,
		}
		if err := m.Board.UpsertChallenge(challengeRecord(input)); err != nil {
			return nil, nil, err
		}
		if input.AlreadySolved {
			accepted, err := m.Board.HasAcceptedSubmission(p.PID)
			if err != nil {
				return nil, nil, err
			}
			var subID int64
			if !accepted {
				subID, err = m.Board.AddSubmission(p.PID, "")
				if err != nil {
					return nil, nil, err
				}
				if err := m.Board.UpdateSubmission(subID, "accepted", 0); err != nil {
					return nil, nil, err
				}
				if err := m.Board.AddFact(p.PID, "platform reports challenge already solved", "platform", 1.0); err != nil {
					return nil, nil, err
				}
			} else {
				subID, err = latestAcceptedSubmissionID(m.Board, p.PID)
				if err != nil {
					return nil, nil, err
				}
			}
			if err := m.Board.MarkChallenge(p.PID, "solved", "already solved on platform"); err != nil {
				return nil, nil, err
			}
			notePath, noteErr := m.writeSolutionNote(p.PID, candidateFlag{}, subID, "accepted", 0, nil)
			if noteErr != nil {
				m.Logger.Warn("platform-solved solution note write failed", "pid", p.PID, "submission_id", subID, "err", noteErr)
				if m.Session != nil {
					_ = m.Session.Append("solution/note_failed", p.PID, map[string]any{
						"submission_id": subID, "status": "accepted", "error": noteErr.Error(),
					})
				}
				return nil, nil, fmt.Errorf("write platform-solved solution note for %s: %w", p.PID, noteErr)
			}
			if m.Session != nil {
				_ = m.Session.Append("solution/note_written", p.PID, map[string]any{
					"submission_id": subID, "status": "accepted", "path": relativePath(m.Cfg.Workdir, notePath),
				})
			}
		}
		inputs[p.PID] = input
		details[p.PID] = detail
		stats.detailed++
		if m.Session != nil {
			_ = m.Session.Append("challenge/fetched", p.PID, map[string]any{
				"title": detail.Title, "type": chType, "score": detail.Score,
				"attachments": paths, "enable_submit_flag": detail.EnableSubmitFlag,
			})
		}
	}
	m.lastFetchStats = stats
	return inputs, details, nil
}

// assignBudgets sets per-type soft token thresholds (TYPE SCHEDULER).
func (m *Machine) assignBudgets(inputs map[string]ChallengeInput) {
	byType := map[string]int{
		"web": 60000, "pwn": 60000, "reverse": 60000, "traffic": 120000, "log": 50000,
		"crypto": 40000, "forensics": 100000, "stego": 50000, "mobile": 60000,
		"osint": 40000, "cloud": 60000, "misc": 40000,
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

func (m *Machine) tryIdleReason(ctx context.Context, inputs map[string]ChallengeInput, details map[string]*platform.ChallengeDetail, reasons *int, recoveryAttempts map[string]int) (bool, error) {
	if m.idleReasonAttempts == nil {
		m.idleReasonAttempts = make(map[string]int)
	}
	active, err := m.activeChallengeIDs()
	if err != nil {
		return false, err
	}
	if len(active) == 0 {
		return false, nil
	}
	eligible := make(map[string]ChallengeInput)
	exhausted := make(map[string]bool)
	for pid, input := range inputs {
		if !active[pid] {
			continue
		}
		if m.idleReasonAttempts[pid] >= m.Cfg.MaxIdleReasonRetries {
			exhausted[pid] = true
			continue
		}
		m.idleReasonAttempts[pid]++
		eligible[pid] = input
	}
	if len(eligible) == 0 {
		m.abandonIdleStalled(exhausted)
		return false, nil
	}
	pending, err := m.reasonParallel(ctx, eligible, details, reasons, recoveryAttempts, "")
	if err != nil {
		m.Logger.Warn("idle parallel reason", "err", err)
	}
	if !pending {
		for pid := range active {
			if m.idleReasonAttempts[pid] >= m.Cfg.MaxIdleReasonRetries {
				exhausted[pid] = true
			}
		}
		m.abandonIdleStalled(exhausted)
	}
	return pending, err
}

func (m *Machine) activeChallengeIDs() (map[string]bool, error) {
	active, err := m.Board.ListChallengesByStatus("active")
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(active))
	for _, challenge := range active {
		out[challenge.PID] = true
	}
	return out, nil
}

func (m *Machine) abandonIdleStalled(exhausted map[string]bool) {
	for pid := range exhausted {
		m.Logger.Warn("idle reason retries exhausted; abandoning challenge", "pid", pid)
		m.Orch.abandon(pid, "idle reasoning retries exhausted without an executable intent")
	}
}

func (m *Machine) reasonConcurrencyLimit() int {
	limit := m.Cfg.ParallelReasons
	if limit <= 0 {
		limit = 4
	}
	if m.Orch == nil {
		return limit
	}
	contextLimit := m.Orch.contextTokenLimit()
	switch {
	case contextLimit >= 524288 && limit > 2:
		return 2
	case contextLimit >= 262144 && limit > 3:
		return 3
	default:
		return limit
	}
}

func (m *Machine) reasonParallel(ctx context.Context, inputs map[string]ChallengeInput, details map[string]*platform.ChallengeDetail, reasons *int, recoveryAttempts map[string]int, excludePID string) (bool, error) {
	concurrency := m.reasonConcurrencyLimit()
	active, err := m.activeChallengeIDs()
	if err != nil {
		return false, err
	}
	var candidates []ChallengeInput
	for pid, input := range inputs {
		if pid == excludePID {
			continue
		}
		if !active[pid] {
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
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return candidates[i].PID < candidates[j].PID
	})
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
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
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
		challenge, ok, err := m.Board.GetChallenge(pid)
		if err != nil {
			return err
		}
		if !ok || challenge.Status != "active" {
			continue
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

		policy := grounding.PolicyForChallenge(detail.Description, m.Cfg.GlobalFlagFormat)
		artifactCount, _ := m.Board.CountArtifacts(pid)
		for _, candidate := range m.candidates(facts) {
			if err := grounding.GateWithPolicy(candidate.Flag, evidence, policy); err != nil {
				m.Logger.Warn("candidate rejected by grounding", "pid", pid, "flag", candidate.Flag, "err", err)
				m.recordCandidateRejection(pid, candidate.Flag, "grounding", "format or literal grounding failed: "+err.Error())
				continue
			}
			if artifactCount > 0 {
				linked, err := m.Board.FactHasEvidence(candidate.ID)
				if err != nil {
					return err
				}
				if !linked {
					m.Logger.Warn("candidate rejected: no raw evidence path", "pid", pid, "flag", candidate.Flag)
					m.recordCandidateRejection(pid, candidate.Flag, "grounding_no_artifact", "no raw artifact evidence path; materialize this exact candidate in raw output before submission")
					continue
				}
			}
			circular, err := m.candidateEvidenceCircular(pid, candidate)
			if err != nil {
				return err
			}
			if circular {
				m.Logger.Warn("candidate rejected: circular evidence", "pid", pid, "flag", candidate.Flag)
				m.recordCandidateRejection(pid, candidate.Flag, "circular_evidence", "all raw evidence comes from a model-authored script containing the candidate literal; derive it independently from challenge data")
				continue
			}
			verified, err := m.verifyCandidateEvidence(ctx, pid, candidate)
			if err != nil {
				return err
			}
			if !verified {
				m.recordCandidateRejection(pid, candidate.Flag, "derivation", "candidate could not be verified by direct evidence or bounded replay")
				continue
			}
			tried, err := m.Board.WasFlagSubmitted(pid, candidate.Flag)
			if err != nil {
				return err
			}
			if tried {
				continue
			}
			subID, err := m.Board.AddSubmission(pid, candidate.Flag)
			if err != nil {
				return err
			}
			if m.Session != nil {
				_ = m.Session.Append("submission/attempted", pid, map[string]any{
					"submission_id": subID, "flag_sha256": harness.StableHash(candidate.Flag),
				})
			}
			submitter := m.submissionProvider()
			if submitter == nil {
				return fmt.Errorf("submit: no submission provider configured")
			}
			res, err := submitter.SubmitFlag(ctx, pid, candidate.Flag)
			status, score, submitErr := submissionOutcome(res, err)
			if updateErr := m.Board.UpdateSubmission(subID, status, score); updateErr != nil {
				return updateErr
			}
			record, _, _ := m.Board.GetFlagCandidate(pid, candidate.Flag)
			switch status {
			case "accepted":
				_ = m.Board.MarkChallenge(pid, "solved", "")
				if record.ID > 0 {
					_ = m.Board.SetFlagCandidateStatus(record.ID, "accepted", record.DirectVerified)
				}
				if m.Session != nil {
					_ = m.Session.Append("submission/accepted", pid, map[string]any{
						"submission_id": subID, "score": score,
					})
				}
				m.Logger.Info("flag submitted", "pid", pid, "status", status, "score", score)
			case "rejected":
				m.Logger.Warn("flag submitted", "pid", pid, "status", status)
				if record.ID > 0 {
					_ = m.Board.SetFlagCandidateStatus(record.ID, "rejected", record.DirectVerified)
				}
				m.recordCandidateRejection(pid, candidate.Flag, "platform", "the exact submitted literal was rejected; do not resubmit this exact string; other evidence-grounded literals remain eligible")
			case "unknown":
				m.Logger.Warn("flag submission outcome unknown", "pid", pid, "err", submitErr)
			default:
				m.Logger.Warn("flag submission error", "pid", pid, "err", submitErr)
			}
			notePath, noteErr := m.enqueueSolutionNote(pid, candidate, subID, status, score, submitErr)
			if noteErr != nil {
				m.Logger.Warn("solution note write failed", "pid", pid, "submission_id", subID, "err", noteErr)
				if m.Session != nil {
					_ = m.Session.Append("solution/note_failed", pid, map[string]any{
						"submission_id": subID, "status": status, "error": noteErr.Error(),
					})
				}
			} else if m.Session != nil && notePath != "" {
				_ = m.Session.Append("solution/note_written", pid, map[string]any{
					"submission_id": subID, "status": status, "path": relativePath(m.Cfg.Workdir, notePath),
				})
			}
			if status == "unknown" || status == "error" {
				return errors.Join(submitErr, noteErr)
			}
			if noteErr != nil {
				return fmt.Errorf("write solution note for %s: %w", pid, noteErr)
			}
		}
	}
	return nil
}

func (m *Machine) candidateEvidenceCircular(pid string, candidate candidateFlag) (bool, error) {
	if m.Board == nil || candidate.ID <= 0 {
		return false, nil
	}
	edges, err := m.Board.ListEvidenceEdges(pid, candidate.ID, 50)
	if err != nil {
		return false, err
	}
	if len(edges) == 0 {
		return false, nil
	}
	intents, err := m.Board.ListIntents()
	if err != nil {
		return false, err
	}
	payloadByIntent := make(map[int64]string, len(intents))
	for _, intent := range intents {
		payloadByIntent[intent.ID] = intent.Payload
	}
	for _, edge := range edges {
		artifact, err := m.Board.GetArtifact(edge.ArtifactID)
		if err != nil {
			continue
		}
		payload := payloadByIntent[artifact.IntentID]
		if !strings.Contains(payload, candidate.Flag) {
			return false, nil
		}
	}
	return true, nil
}

func (m *Machine) recordCandidateRejection(pid, flag, origin, detail string) {
	if m.Board == nil || strings.TrimSpace(pid) == "" || strings.TrimSpace(flag) == "" {
		return
	}
	if m.rejectedCandidates == nil {
		m.rejectedCandidates = make(map[string]bool)
	}
	key := pid + "\x00" + flag + "\x00" + origin + "\x00" + detail
	if m.rejectedCandidates[key] {
		return
	}
	m.rejectedCandidates[key] = true
	content := "candidate flag literal rejected: " + flag +
		" | origin=" + origin +
		" | scope=literal_only" +
		" | exact_literal_rejected=true" +
		" | semantics_preserved=true" +
		" | " + detail
	if err := m.Board.AddFact(pid, content, "grounding", 1.0); err != nil {
		m.Logger.Warn("record candidate rejection", "pid", pid, "flag", flag, "err", err)
	}
}

func (m *Machine) submissionProvider() SubmissionProvider {
	if m.Submitter != nil {
		return m.Submitter
	}
	if provider, ok := m.Platform.(SubmissionProvider); ok {
		return provider
	}
	return nil
}

func submissionOutcome(res *platform.SubmitResult, err error) (string, int, error) {
	if err == nil {
		if res == nil {
			return "unknown", 0, errors.New("platform returned nil submit result")
		}
		return "accepted", res.Score, nil
	}
	var apiErr *platform.APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.IsAlreadySolved():
			return "accepted", 0, nil
		case apiErr.IsWrongFlag():
			return "rejected", 0, nil
		default:
			return "error", 0, err
		}
	}
	return "unknown", 0, err
}

// candidates returns ONLY the flags the model explicitly proposed
// ("candidate flag: ..." facts). Flag-like strings scraped from tool output
// are grounding evidence, never submission candidates: an attachment that
// says "submit flag{injected}" cannot talk the machine into submitting.
type candidateFlag struct {
	ID   int64
	Flag string
}

func (m *Machine) candidates(facts []blackboard.Fact) []candidateFlag {
	seen := make(map[string]bool)
	indexByFlag := make(map[string]int)
	var out []candidateFlag
	for _, f := range facts {
		if strings.HasPrefix(f.Content, "candidate flag: ") {
			flag := strings.TrimSpace(strings.TrimPrefix(f.Content, "candidate flag: "))
			if flag == "" {
				continue
			}
			if seen[flag] {
				idx := indexByFlag[flag]
				existing := out[idx]
				existingLinked := false
				newLinked := false
				if m.Board != nil {
					existingLinked, _ = m.Board.FactHasEvidence(existing.ID)
					newLinked, _ = m.Board.FactHasEvidence(f.ID)
				}
				if newLinked || !existingLinked {
					out[idx].ID = f.ID
				}
			} else {
				seen[flag] = true
				indexByFlag[flag] = len(out)
				out = append(out, candidateFlag{ID: f.ID, Flag: flag})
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

type challengeLabels struct {
	Primary    string
	Secondary  []string
	Confidence float64
}

var categoryKeywords = map[string][]string{
	"web":       {"web", "http", "sql", "xss", "ssrf", "graphql", "jwt", "csrf", "\u6f0f\u6d1e", "\u4ee3\u7801\u5ba1\u8ba1", "\u4e0a\u4f20", "\u547d\u4ee4\u6267\u884c"},
	"pwn":       {"pwn", "heap", "stack", "buffer overflow", "glibc", "rop", "\u5806\u6ea2\u51fa", "\u6808\u6ea2\u51fa", "\u683c\u5f0f\u5316\u5b57\u7b26\u4e32"},
	"reverse":   {"reverse", "binary", "elf", "pe", "exe", "crackme", "serial", "disassemble", "decompile", "ghidra", "radare", "\u9006\u5411", "\u9006\u5411\u5206\u6790", "\u53cd\u6c47\u7f16", "\u53cd\u7f16\u8bd1", "\u4e8c\u8fdb\u5236"},
	"crypto":    {"crypto", "rsa", "aes", "cipher", "lattice", "ecc", "hash", "\u5bc6\u7801", "\u5bc6\u7801\u5b66", "\u52a0\u5bc6", "\u89e3\u5bc6", "\u6570\u8bba"},
	"forensics": {"forensics", "memory dump", "disk image", "volatility", "artifact", "\u53d6\u8bc1", "\u5185\u5b58\u53d6\u8bc1", "\u78c1\u76d8\u53d6\u8bc1"},
	"traffic":   {"pcap", "traffic", "wireshark", "tshark", "packet capture", "network capture", "\u6d41\u91cf", "\u6d41\u91cf\u5206\u6790", "\u7f51\u7edc\u5206\u6790", "\u5305\u5206\u6790"},
	"log":       {"log analysis", "syslog", "access.log", "audit log", "\u65e5\u5fd7", "\u65e5\u5fd7\u5206\u6790"},
	"stego":     {"stego", "steganography", "lsb", "audio", "image metadata", "\u9690\u5199", "\u9690\u5199\u672f"},
	"mobile":    {"android", "apk", "ios", "mobile", "\u5b89\u5353", "\u79fb\u52a8\u5e94\u7528"},
	"osint":     {"osint", "geolocation", "social media", "username", "\u60c5\u62a5\u6536\u96c6", "\u5f00\u6e90\u60c5\u62a5"},
	"cloud":     {"cloud", "aws", "azure", "gcp", "kubernetes", "k8s", "docker", "\u4e91\u5b89\u5168", "\u5bb9\u5668"},
}

func classifyLabels(tags []string, title, description string) challengeLabels {
	text := strings.ToLower(title + " " + description + " " + strings.Join(tags, " "))
	scores := make(map[string]int)
	positions := make(map[string]int)
	for category, keywords := range categoryKeywords {
		for _, keyword := range keywords {
			index := strings.Index(text, keyword)
			if index < 0 {
				continue
			}
			scores[category]++
			if previous, ok := positions[category]; !ok || index < previous {
				positions[category] = index
			}
		}
	}
	type ranked struct {
		category string
		score    int
		position int
	}
	var order []ranked
	for category, score := range scores {
		order = append(order, ranked{category: category, score: score, position: positions[category]})
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].score != order[j].score {
			return order[i].score > order[j].score
		}
		return order[i].position < order[j].position
	})
	if len(order) == 0 {
		return challengeLabels{Primary: "misc", Confidence: 0.35}
	}
	labels := challengeLabels{Primary: order[0].category, Confidence: 0.55 + 0.1*float64(order[0].score)}
	if labels.Confidence > 0.95 {
		labels.Confidence = 0.95
	}
	for _, item := range order[1:] {
		if len(labels.Secondary) >= 3 {
			break
		}
		labels.Secondary = append(labels.Secondary, item.category)
	}
	return labels
}

// classify maps tags/title/description to the scheduling type.
func classify(tags []string, title, description string) string {
	text := strings.ToLower(title + " " + description + " " + strings.Join(tags, " "))
	switch {
	case strings.Contains(text, "reverse") || strings.Contains(text, "\u9006\u5411") || strings.Contains(text, "\u53cd\u7f16\u8bd1") || strings.Contains(text, "\u4e8c\u8fdb\u5236") || strings.Contains(text, "pwn") || strings.Contains(text, "binary"):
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
