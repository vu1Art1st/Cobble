package gateway

import (
	"errors"
	"fmt"
	"sync"
)

// ErrBudgetExhausted is the circuit breaker: when raised for a challenge,
// the orchestrator must abandon that challenge and record the reason, never
// loop. The acceptance test for M2 builds on exactly this behavior.
type ErrBudgetExhausted struct {
	ChallengeID string
	Scope       string // "total" or "challenge"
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

// Budget tracks total and per-challenge token spending. All calls must
// Reserve before hitting the model and Commit the real usage afterwards.
type Budget struct {
	mu           sync.Mutex
	totalLimit   int
	totalSpent   int
	challengeCap map[string]int // optional per-challenge ceilings
	challenge    map[string]int // spent per challenge
}

// NewBudget creates a budget with a hard total limit (tokens).
func NewBudget(totalLimit int) *Budget {
	return &Budget{
		totalLimit:   totalLimit,
		challengeCap: make(map[string]int),
		challenge:    make(map[string]int),
	}
}

// SetChallengeLimit caps one challenge's token spending.
func (b *Budget) SetChallengeLimit(challengeID string, limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.challengeCap[challengeID] = limit
}

// Reserve checks that at least minTokens are still available for the
// challenge (and globally) without spending them yet.
func (b *Budget) Reserve(challengeID string, minTokens int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if minTokens < 0 {
		minTokens = 0
	}
	if b.totalLimit-b.totalSpent < minTokens {
		return &ErrBudgetExhausted{ChallengeID: challengeID, Scope: "total", Spent: b.totalSpent, Limit: b.totalLimit}
	}
	if cap, ok := b.challengeCap[challengeID]; ok {
		if cap-b.challenge[challengeID] < minTokens {
			return &ErrBudgetExhausted{ChallengeID: challengeID, Scope: "challenge", Spent: b.challenge[challengeID], Limit: cap}
		}
	}
	return nil
}

// Commit records actual usage. It never fails: usage is already spent; the
// next Reserve call will trip the breaker.
func (b *Budget) Commit(challengeID string, u Usage) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.totalSpent += u.TotalTokens
	b.challenge[challengeID] += u.TotalTokens
}

// Snapshot returns (totalSpent, totalLimit).
func (b *Budget) Snapshot() (spent, limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.totalSpent, b.totalLimit
}
