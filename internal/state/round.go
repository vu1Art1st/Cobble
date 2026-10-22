package state

import "time"

// RoundClock tracks the 90-minute round boundary with a hard wrap-up lead.
type RoundClock struct {
	Start      time.Time
	Duration   time.Duration // 90 minutes in production
	WrapUpLead time.Duration // 5 minutes in production
}

// NewRoundClock builds a clock starting now with the given duration.
func NewRoundClock(duration, wrapUpLead time.Duration) *RoundClock {
	return &RoundClock{Start: time.Now(), Duration: duration, WrapUpLead: wrapUpLead}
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
	elapsed := now.Sub(c.Start)
	switch {
	case elapsed >= c.Duration:
		return PhaseEnded
	case elapsed >= c.Duration-c.WrapUpLead:
		return PhaseWrapUp
	default:
		return PhaseRunning
	}
}

// Remaining reports the time left until the round ends.
func (c *RoundClock) Remaining(now time.Time) time.Duration {
	r := c.Duration - now.Sub(c.Start)
	if r < 0 {
		return 0
	}
	return r
}
