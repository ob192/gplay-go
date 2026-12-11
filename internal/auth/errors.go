package auth

import (
	"errors"
	"fmt"
	"time"
)

// Sentinel errors. Match them with errors.Is; the concrete type is *Error.
var (
	// ErrBadCredentials: the OAuth token was rejected (wrong, expired, or
	// already used; it is single-use). Get a new one from the browser.
	ErrBadCredentials = errors.New("auth: credentials rejected")
	// ErrTokenExpired: the AAS token no longer works. Run the OAuth exchange again.
	ErrTokenExpired = errors.New("auth: token expired or revoked")
	// ErrNeedsBrowser: Google wants the account owner to sign in through a
	// browser first (security check, new terms, verification).
	ErrNeedsBrowser = errors.New("auth: browser sign-in required")
	// ErrRateLimited: too many requests. Wait before retrying.
	ErrRateLimited = errors.New("auth: rate limited")
	// ErrUnexpectedResponse: the reply had no token and no recognised error.
	ErrUnexpectedResponse = errors.New("auth: unexpected response")
)

// Step names which exchange failed.
type Step string

const (
	StepAAS  Step = "oauth-to-aas"
	StepAuth Step = "aas-to-auth"
)

// Error is a failed token exchange. It never contains a token or email.
type Error struct {
	Step       Step
	Kind       error         // one of the sentinels above
	Status     int           // HTTP status
	Code       string        // Google's "Error=" value, e.g. "BadAuthentication"
	RetryAfter time.Duration // from Retry-After when rate limited
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("%v (step %s, HTTP %d", e.Kind, e.Step, e.Status)
	if e.Code != "" {
		msg += ", Google error " + e.Code
	}
	if e.RetryAfter > 0 {
		msg += fmt.Sprintf(", retry after %s", e.RetryAfter)
	}
	return msg + ")"
}

// Unwrap lets errors.Is match the sentinel.
func (e *Error) Unwrap() error { return e.Kind }

// classify maps a reply to a sentinel. Google reports most failures in the
// body ("Error=...") with a 4xx status; the body wins over the status.
func classify(step Step, status int, code string) error {
	switch code {
	case "BadAuthentication":
		if step == StepAAS {
			return ErrBadCredentials
		}
		return ErrTokenExpired
	// NeedsBrowser and CaptchaRequired both mean a person must sign in once
	// in a browser. Unknown codes fall through and keep their Code.
	case "NeedsBrowser", "CaptchaRequired":
		return ErrNeedsBrowser
	}
	switch {
	case status == 429:
		return ErrRateLimited
	case status == 401 || status == 403:
		if step == StepAAS {
			return ErrBadCredentials
		}
		return ErrTokenExpired
	}
	return ErrUnexpectedResponse
}
