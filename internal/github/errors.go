package github

import (
	"context"
	"errors"
	"net/http"
	"time"

	gh "github.com/google/go-github/v88/github"
)

// Error codes sent to the browser.
const (
	CodeTokenInvalid     = "token_invalid"
	CodePermissionDenied = "permission_denied"
	CodeNotFound         = "not_found"
	CodeRateLimited      = "rate_limited"
	CodeUnavailable      = "github_unavailable"
	CodeEmptyRepository  = "empty_repository"
	CodeIsFile           = "is_file"
	CodeIsDirectory      = "is_directory"
	CodeLogExpired       = "log_expired"
	CodeLogNotReady      = "log_not_ready"
	CodeUnsupportedMedia = "unsupported_media"
)

// Error is a failure with a stable code and a message safe to show.
type Error struct {
	Code    string
	Message string
	ResetAt *time.Time
	// Ref is set when the ref exists but the path does not exist on it.
	Ref   string
	cause error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return e.Code + ": " + e.cause.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.cause }

func newError(code, message string) *Error { return &Error{Code: code, Message: message} }

func rateLimited(reset time.Time) *Error {
	return &Error{Code: CodeRateLimited, Message: "GitHub's rate limit is exhausted.", ResetAt: &reset}
}

func notFound() *Error {
	return newError(CodeNotFound, "Not found on GitHub, or the token cannot see it.")
}

func hasCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

func statusError(status int, cause error) *Error {
	var e *Error
	switch {
	case status == http.StatusUnauthorized:
		e = newError(CodeTokenInvalid, "GitHub rejected the server's token. It is invalid or expired and must be replaced.")
	case status == http.StatusForbidden:
		e = newError(CodePermissionDenied, "The server's token does not have permission to read this data.")
	case status == http.StatusConflict:
		e = newError(CodeEmptyRepository, "This repository is empty.")
	case status >= 400 && status < 500:
		e = notFound()
	default:
		e = newError(CodeUnavailable, "GitHub is unavailable. Try again in a moment.")
	}
	e.cause = cause
	return e
}

// mapError turns any client failure into an *Error.
func mapError(err error) error {
	if err == nil {
		return nil
	}
	var own *Error
	if errors.As(err, &own) {
		return own
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	var resp *gh.ErrorResponse
	if errors.As(err, &resp) && resp.Response != nil {
		return statusError(resp.Response.StatusCode, err)
	}
	return statusError(0, err)
}
