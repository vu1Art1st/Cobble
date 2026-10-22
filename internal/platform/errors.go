package platform

import (
	"errors"
	"fmt"
)

// Sentinel errors callers can branch on.
var (
	// ErrAuthLoop means re-login was attempted MaxAuthAttempts times and the
	// platform still answered login_required — the state machine must stop,
	// never spin.
	ErrAuthLoop = errors.New("platform: authentication loop detected, giving up")

	// ErrUnauthorized covers HTTP 401/403 which must not be retried blindly.
	ErrUnauthorized = errors.New("platform: unauthorized")

	// ErrForbiddenHost covers attachment URLs outside the same-origin/whitelist.
	ErrForbiddenHost = errors.New("platform: forbidden attachment host")

	// ErrInvalidObjectID covers malformed pid/tid values.
	ErrInvalidObjectID = errors.New("platform: invalid object id")
)

// APIError is a business-layer error: HTTP may be 200, but the response body's
// `err` field is non-null. Business errors never enter the generic network
// retry loop; they are classified by ErrCode semantics.
type APIError struct {
	StatusCode int
	ErrCode    string // value of the `err` field
	Msg        string // value of the `msg` field, if any
}

func (e *APIError) Error() string {
	if e.Msg != "" {
		return fmt.Sprintf("platform: api error %q: %s", e.ErrCode, e.Msg)
	}
	return fmt.Sprintf("platform: api error %q (http %d)", e.ErrCode, e.StatusCode)
}

// IsLoginRequired reports whether the error means "not logged in" (either the
// English contract code or the Chinese message some endpoints return).
func (e *APIError) IsLoginRequired() bool {
	return e.ErrCode == "login_required" || e.ErrCode == "未登录"
}

// IsDisable reports a hard stop: the platform explicitly disabled something.
func (e *APIError) IsDisable() bool {
	return e.ErrCode == "disable"
}

// IsWrongFlag reports a rejected flag submission.
func (e *APIError) IsWrongFlag() bool {
	return e.ErrCode == "wrong_flag"
}

// IsAlreadySolved reports a correct but already-scored submission.
func (e *APIError) IsAlreadySolved() bool {
	return e.ErrCode == "already_solved"
}

// IsGameUnavailable covers game_not_started / game_paused / game_over.
func (e *APIError) IsGameUnavailable() bool {
	switch e.ErrCode {
	case "game_not_started", "game_paused", "game_over", "CTF NOT STARTED":
		return true
	}
	return false
}

// IsRetryableHTTP reports whether an HTTP status should be retried with
// exponential backoff (network layer classification).
func IsRetryableHTTP(status int) bool {
	return status == 408 || status == 429 || status >= 500
}
