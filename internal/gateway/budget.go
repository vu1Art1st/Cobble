package gateway

import (
	"errors"
	"fmt"
	"sync"
)

// ErrBudgetExhausted is the circuit breaker for hard caps. Challenge and
// recovery caps are hard only when explicitly configured as hard. Total and
// normal challenge thresholds are soft by default.
type ErrBudgetExhausted struct {
	ChallengeID string
	Scope       string // "total", "challenge", or "recovery"
	Spent       int
	Limit       int
}

func (e *ErrBudgetExhausted) Error() string {
	return fmt.Sprintf("gateway: %s token budget exhausted for %s: spent %d of %d", e.Scope, e.ChallengeID, e.Spent, e.Limit)
}

// IsBudgetExhausted reports whether err is (or wraps) a budget error.
func IsBudgetExhausted(err error) bool {
	var e *ErrBudgetExhausted
	return errors.As(err, &e)
}

// IsTotalBudgetExhausted reports whether err is a hard total-budget error.
func IsTotalBudgetExhausted(err error) bool {
	var e *ErrBudgetExhausted
	return errors.As(err, &e) && e.Scope == "total"
}

// Budget tracks observed total and per-challenge token spending. All calls
// must Reserve before hitting the model and Commit the real usage afterwards.
//
// Soft thresholds are observational only. Hard caps are opt-in and should be
// reserved for explicit cost/rate protection.
type Budget struct {
	mu                 sync.Mutex
	softTotalLimit     int
	hardTotalLimit     int
	totalSpent         int
	softChallengeLimit map[string]int
	hardChallengeCap   map[string]int
	challenge          map[string]int // spent per challenge
	recoveryCap        map[string]int // optional recovery allowance above normal cap
	recoverySpent      map[string]int
	nextReservation    uint64
	reservations       map[uint64]budgetReservation
}

type budgetReservation struct {
	challengeID string
	tokens      int
	recovery    bool
}

// NewBudget creates a budget with a soft total token threshold. A soft limit
// is observational only and never causes Reserve to fail.
func NewBudget(softTotalLimit int) *Budget {
	if softTotalLimit < 0 {
		softTotalLimit = 0
	}
	return &Budget{
		softTotalLimit:     softTotalLimit,
		softChallengeLimit: make(map[string]int),
		hardChallengeCap:   make(map[string]int),
		challenge:          make(map[string]int),
		recoveryCap:        make(map[string]int),
		recoverySpent:      make(map[string]int),
		reservations:       make(map[uint64]budgetReservation),
	}
}

// SetTotalHardLimit enables an optional hard total cap for cost/rate control.
// Leave it unset for competition runs where cost is not known in advance.
func (b *Budget) SetTotalHardLimit(limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if limit < 0 {
		limit = 0
	}
	b.hardTotalLimit = limit
}

// SetChallengeLimit sets a soft per-challenge monitoring threshold. It does
// not block model calls by itself.
func (b *Budget) SetChallengeLimit(challengeID string, limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if limit < 0 {
		limit = 0
	}
	b.softChallengeLimit[challengeID] = limit
}

// SetChallengeHardLimit enables an optional hard cap for one challenge.
func (b *Budget) SetChallengeHardLimit(challengeID string, limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if limit < 0 {
		limit = 0
	}
	b.hardChallengeCap[challengeID] = limit
}

// SetRecoveryLimit adds a bounded recovery allowance for one challenge. It is
// used only after an explicitly configured hard challenge budget is exhausted.
func (b *Budget) SetRecoveryLimit(challengeID string, limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recoveryCap[challengeID] = limit
}

// ReserveRecovery checks the optional hard total cap and the recovery allowance.
func (b *Budget) ReserveRecovery(challengeID string, minTokens int) (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if minTokens < 0 {
		minTokens = 0
	}
	if b.hardTotalLimit > 0 && b.hardTotalLimit-b.totalSpent-b.reservedTokens(true, "") < minTokens {
		return 0, &ErrBudgetExhausted{ChallengeID: challengeID, Scope: "total", Spent: b.totalSpent, Limit: b.hardTotalLimit}
	}
	if cap, ok := b.recoveryCap[challengeID]; ok {
		if cap-b.recoverySpent[challengeID]-b.reservedTokens(true, challengeID) < minTokens {
			return 0, &ErrBudgetExhausted{ChallengeID: challengeID, Scope: "recovery", Spent: b.recoverySpent[challengeID], Limit: cap}
		}
	}
	return b.addReservationLocked(challengeID, minTokens, true), nil
}

// CommitRecovery records recovery usage. It counts toward observed total
// spending but is tracked separately from the challenge's normal cap.
func (b *Budget) CommitRecovery(challengeID string, u Usage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.totalSpent += u.TotalTokens
	b.challenge[challengeID] += u.TotalTokens
	b.recoverySpent[challengeID] += u.TotalTokens
}

// ReleaseReservation removes an outstanding allowance reservation when a
// reserved model call cannot commit usage.
func (b *Budget) ReleaseReservation(id uint64) {
	if id == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.reservations, id)
}

// RecoverySnapshot returns recovery spending for one challenge.
func (b *Budget) RecoverySnapshot(challengeID string) (spent, limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.recoverySpent[challengeID], b.recoveryCap[challengeID]
}

// RecoveryRemaining reports the recovery allowance still available. ok is
// false when no recovery cap was configured for the challenge.
func (b *Budget) RecoveryRemaining(challengeID string) (int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cap, ok := b.recoveryCap[challengeID]
	if !ok {
		return 0, false
	}
	remaining := cap - b.recoverySpent[challengeID]
	if remaining < 0 {
		remaining = 0
	}
	return remaining, true
}

// Reserve checks that at least minTokens are still available for optional
// hard total and challenge caps without spending them yet.
func (b *Budget) Reserve(challengeID string, minTokens int) (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if minTokens < 0 {
		minTokens = 0
	}
	if b.hardTotalLimit > 0 && b.hardTotalLimit-b.totalSpent-b.reservedTokens(false, "") < minTokens {
		return 0, &ErrBudgetExhausted{ChallengeID: challengeID, Scope: "total", Spent: b.totalSpent, Limit: b.hardTotalLimit}
	}
	if cap, ok := b.hardChallengeCap[challengeID]; ok && cap-b.challenge[challengeID]-b.reservedTokens(false, challengeID) < minTokens {
		return 0, &ErrBudgetExhausted{ChallengeID: challengeID, Scope: "challenge", Spent: b.challenge[challengeID], Limit: cap}
	}
	return b.addReservationLocked(challengeID, minTokens, false), nil
}

func (b *Budget) addReservationLocked(challengeID string, minTokens int, recovery bool) uint64 {
	id := b.nextReservation + 1
	b.nextReservation = id
	b.reservations[id] = budgetReservation{challengeID: challengeID, tokens: minTokens, recovery: recovery}
	return id
}

func (b *Budget) reservedTokens(recovery bool, challengeID string) int {
	total := 0
	for _, reservation := range b.reservations {
		if reservation.recovery == recovery && (challengeID == "" || reservation.challengeID == challengeID) {
			total += reservation.tokens
		}
	}
	return total
}

// Commit records actual usage. It never fails: usage is already spent; the
// next Reserve call may trip a configured hard cap.
func (b *Budget) Commit(challengeID string, u Usage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.totalSpent += u.TotalTokens
	b.challenge[challengeID] += u.TotalTokens
}

// TotalSoftExceeded reports whether observed total usage is at or above the
// soft monitoring threshold.
func (b *Budget) TotalSoftExceeded() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.softTotalLimit > 0 && b.totalSpent >= b.softTotalLimit
}

// ChallengeSoftExceeded reports whether a challenge crossed its soft threshold.
func (b *Budget) ChallengeSoftExceeded(challengeID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	limit := b.softChallengeLimit[challengeID]
	return limit > 0 && b.challenge[challengeID] >= limit
}

// Snapshot returns (totalSpent, softTotalLimit).
func (b *Budget) Snapshot() (spent, limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.totalSpent, b.softTotalLimit
}

// ChallengeSnapshot returns (spent, softLimit) for one challenge.
func (b *Budget) ChallengeSnapshot(challengeID string) (spent, softLimit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.challenge[challengeID], b.softChallengeLimit[challengeID]
}
