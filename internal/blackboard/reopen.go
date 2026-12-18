package blackboard

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Explicit reopen errors. They map onto stable CLI/BFF error codes.
var (
	ErrChallengeUnknown          = errors.New("blackboard: unknown challenge")
	ErrChallengeNotSolved        = errors.New("blackboard: challenge is not solved")
	ErrChallengeArchived         = errors.New("blackboard: challenge is archived")
	ErrReopenReasonRequired      = errors.New("blackboard: reopen reason is required")
	ErrReopenSourceInvalid       = errors.New("blackboard: invalid reopen source")
	ErrReopenFactAnchorMalformed = errors.New("blackboard: malformed reopen feedback fact")
)

// ReopenOutcome is the auditable result of one explicit reopen request.
type ReopenOutcome struct {
	ChallengeID        string `json:"challenge_id"`
	Status             string `json:"status"`
	Reopened           bool   `json:"reopened"`
	Revision           int64  `json:"revision,omitempty"`
	FeedbackFactID     int64  `json:"feedback_fact_id"`
	FeedbackFactSource string `json:"feedback_fact_source"`
	FeedbackFactBody   string `json:"feedback_fact_content"`
}

// ReopenChallenge moves a solved challenge back to active by appending one
// external-feedback fact. Ordinary MarkChallenge still rejects solved -> active.
// Repeated calls while already active are idempotent and never append a second
// fact. Old submissions, candidates and facts are preserved untouched.
func (b *Blackboard) ReopenChallenge(challengeID, reason, source string) (ReopenOutcome, error) {
	challengeID = strings.TrimSpace(challengeID)
	if challengeID == "" {
		return ReopenOutcome{}, ErrChallengeUnknown
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ReopenOutcome{}, ErrReopenReasonRequired
	}
	if utf8.RuneCountInString(reason) > 2000 {
		return ReopenOutcome{}, fmt.Errorf("%w: reason is too long", ErrReopenReasonRequired)
	}
	source = strings.TrimSpace(source)
	if source == "" {
		source = "operator"
	}
	if utf8.RuneCountInString(source) > 128 || strings.ContainsAny(source, " \t\r\n") {
		return ReopenOutcome{}, ErrReopenSourceInvalid
	}

	tx, err := b.db.Begin()
	if err != nil {
		return ReopenOutcome{}, err
	}
	defer tx.Rollback()

	workbench, workbenchFound, err := b.findWorkbenchChallenge(tx, challengeID)
	if err != nil {
		return ReopenOutcome{}, err
	}
	var runtime Challenge
	runtimeFound := false
	if workbenchFound {
		probe := workbench.ExternalID
		if probe == "" {
			probe = workbench.ID
		}
		runtime, runtimeFound, err = getRuntimeChallenge(tx, probe)
		if err != nil {
			return ReopenOutcome{}, err
		}
		if workbench.Status == "archived" {
			return ReopenOutcome{}, ErrChallengeArchived
		}
		if workbench.Status != "solved" && workbench.Status != "active" {
			return ReopenOutcome{}, ErrChallengeNotSolved
		}
	} else {
		runtime, runtimeFound, err = getRuntimeChallenge(tx, challengeID)
		if err != nil {
			return ReopenOutcome{}, err
		}
		if !runtimeFound {
			return ReopenOutcome{}, ErrChallengeUnknown
		}
	}

	scopeColumn := ""
	var scopeArgs []any
	factChallengeID := challengeID
	if workbenchFound {
		factChallengeID = workbench.ID
		if runtimeFound {
			factChallengeID = runtime.PID
		} else if workbench.ExternalID != "" {
			factChallengeID = workbench.ExternalID
		}
		scopeColumn, scopeArgs = challengeScopeArgs(workbench)
	} else {
		factChallengeID = runtime.PID
		scopeColumn, scopeArgs = "(challenge_id=? OR challenge_id=?)", []any{runtime.PID, runtime.PID}
	}

	if workbenchFound && workbench.Status == "active" || !workbenchFound && runtime.Status == "active" {
		factID, content, factSource, err := latestReopenFact(tx, scopeColumn, scopeArgs)
		if err != nil {
			return ReopenOutcome{}, err
		}
		if factID == 0 {
			return ReopenOutcome{}, ErrChallengeNotSolved
		}
		status := "active"
		revision := int64(0)
		if workbenchFound {
			revision = workbench.Revision
		}
		outcome := ReopenOutcome{
			ChallengeID: challengeID, Status: status, Reopened: false, Revision: revision,
			FeedbackFactID: factID, FeedbackFactSource: factSource, FeedbackFactBody: content,
		}
		if err := tx.Commit(); err != nil {
			return ReopenOutcome{}, err
		}
		return outcome, nil
	}

	now := time.Now()
	nowUnix := now.Unix()
	content := fmt.Sprintf("external feedback (source=%s, at=%s): %s",
		source, now.UTC().Format(time.RFC3339), reason)
	factSource := "reopen:" + source
	res, err := tx.Exec(`INSERT INTO facts(challenge_id, content, source, confidence, created_at) VALUES(?, ?, ?, ?, ?)`,
		factChallengeID, content, factSource, 1.0, nowUnix)
	if err != nil {
		return ReopenOutcome{}, err
	}
	factID, err := res.LastInsertId()
	if err != nil {
		return ReopenOutcome{}, err
	}
	if runtimeFound {
		if _, err := tx.Exec(`UPDATE challenges SET status='active', abandon_reason='', updated_at=? WHERE pid=?`,
			nowUnix, runtime.PID); err != nil {
			return ReopenOutcome{}, err
		}
	}
	outcome := ReopenOutcome{
		ChallengeID: challengeID, Status: "active", Reopened: true,
		FeedbackFactID: factID, FeedbackFactSource: factSource, FeedbackFactBody: content,
	}
	if workbenchFound {
		workbench.Status = "active"
		workbench.Revision++
		workbench.UpdatedAt = WorkbenchNow()
		if _, err := tx.Exec(`UPDATE workbench_challenges SET status=?, revision=?, updated_at=? WHERE id=?`,
			workbench.Status, workbench.Revision, workbench.UpdatedAt, workbench.ID); err != nil {
			return ReopenOutcome{}, err
		}
		outcome.Revision = workbench.Revision
	}
	// Anchoring in the graph is best effort for a runtime-only challenge, but a
	// malformed anchor must never be silently half-written.
	if workbenchFound {
		outcome.ChallengeID = workbench.ID
	}
	if err := tx.Commit(); err != nil {
		return ReopenOutcome{}, err
	}
	return outcome, nil
}

func getRuntimeChallenge(q rowQuerier, pid string) (Challenge, bool, error) {
	var c Challenge
	err := q.QueryRow(`SELECT pid, title, type, score, generation, secondary_types, type_confidence,
		status, abandon_reason, created_at, updated_at FROM challenges WHERE pid=?`, pid).
		Scan(&c.PID, &c.Title, &c.Type, &c.Score, &c.Generation, &c.SecondaryTypes, &c.TypeConfidence,
			&c.Status, &c.AbandonReason, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Challenge{}, false, nil
	}
	if err != nil {
		return Challenge{}, false, err
	}
	return c, true, nil
}

func latestReopenFact(q rowQuerier, scope string, args []any) (int64, string, string, error) {
	query := `SELECT id, content, source FROM facts WHERE ` + scope +
		` AND source LIKE 'reopen:%' ORDER BY id DESC LIMIT 1`
	var id int64
	var content, source string
	err := q.QueryRow(query, args...).Scan(&id, &content, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", "", nil
	}
	if err != nil {
		return 0, "", "", err
	}
	return id, content, source, nil
}
