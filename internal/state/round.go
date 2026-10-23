package state

import (
	"context"
	"time"
)

// RoundClock tracks the 90-minute round boundary with a hard wrap-up lead.
type RoundClock struct {
	Start      time.Time
	Duration   time.Duration // 90 minutes in production
	WrapUpLead time.Duration // 5 minutes in production
	Deadline   time.Time     // optional fixed deadline preserved across restarts
}

// NewRoundClock builds a clock starting now with the given duration.
func NewRoundClock(duration, wrapUpLead time.Duration) *RoundClock {
	return NewRoundClockUntil(time.Now().Add(duration), duration, wrapUpLead)
}

// NewRoundClockUntil builds a clock with a fixed deadline. The deadline is
// authoritative so supervisor restarts cannot extend the contest round.
func NewRoundClockUntil(deadline time.Time, duration, wrapUpLead time.Duration) *RoundClock {
	if deadline.IsZero() {
		deadline = time.Now().Add(duration)
	}
	return &RoundClock{
		Start: deadline.Add(-duration), Duration: duration,
		WrapUpLead: wrapUpLead, Deadline: deadline,
	}
}

// Phase is the coarse scheduling phase of the round.
type Phase string

const (
	PhaseRunning Phase = "running"
	PhaseWrapUp  Phase = "wrapup" // last minutes: only grounded submit intents
	PhaseEnded   Phase = "ended"  // hard stop: no model/tool calls
)

// PhaseAt reports the phase at time now.
func (c *RoundClock) PhaseAt(now time.Time) Phase {
	end := c.Deadline
	if end.IsZero() {
		end = c.Start.Add(c.Duration)
	}
	switch {
	case !now.Before(end):
		return PhaseEnded
	case !now.Before(end.Add(-c.WrapUpLead)):
		return PhaseWrapUp
	default:
		return PhaseRunning
	}
}

// Remaining reports the time left until the round ends.
func (c *RoundClock) Remaining(now time.Time) time.Duration {
	end := c.Deadline
	if end.IsZero() {
		end = c.Start.Add(c.Duration)
	}
	r := end.Sub(now)
	if r < 0 {
		return 0
	}
	return r
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
