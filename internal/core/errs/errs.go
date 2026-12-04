// Package errs is icore's error contract: one error type carrying an exit code, the
// stable exit codes and their machine-readable names, the mapping from API errors,
// and the JSON error object written with --json. The CLI and the MCP server both
// report failures through it, so a script and an agent see the same codes.
package errs

import (
	"errors"
	"fmt"

	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

// Exit codes. Documented in `icore help exit-codes` and docs/reference.md; changing
// one is a breaking change (docs/versioning.md).
const (
	OK        = 0
	General   = 1 // general failure; also a failed run or connection test
	Usage     = 2 // bad flags, arguments or input, or a confirmation is needed
	Auth      = 3 // not signed in, expired, or forbidden
	NotFound  = 4
	Conflict  = 5
	Retryable = 6 // rate limited or temporarily unavailable
	Network   = 7 // could not reach the server, TLS failure
	// Interrupted follows the shell convention 128 + SIGINT.
	Interrupted = 130
)

// Names are the stable machine-readable names of the exit codes in JSON errors.
var Names = map[int]string{
	General:     "error",
	Usage:       "usage",
	Auth:        "auth",
	NotFound:    "not_found",
	Conflict:    "conflict",
	Retryable:   "retryable",
	Network:     "network",
	Interrupted: "interrupted",
}

// Error is an error with an exit code and an optional hint for the user.
type Error struct {
	Code      int
	Message   string
	Hint      string
	Retryable bool
	RequestID string
	Err       error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return Names[e.Code]
}

func (e *Error) Unwrap() error { return e.Err }

// Usagef returns a usage error (exit 2).
func Usagef(format string, a ...any) *Error {
	return &Error{Code: Usage, Message: fmt.Sprintf(format, a...)}
}

// From converts any error into *Error: API errors get their exit code, anything else
// is a general failure.
func From(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	var ce *client.Error
	if errors.As(err, &ce) {
		return FromClient(ce)
	}
	return &Error{Code: General, Message: err.Error(), Err: err}
}

// FromClient maps an API error to its exit code.
func FromClient(e *client.Error) *Error {
	out := &Error{Message: e.Message, Hint: e.Hint, RequestID: e.RequestID, Retryable: e.Retryable(), Err: e}
	switch e.Kind {
	case client.KindAuth, client.KindForbidden:
		out.Code = Auth
	case client.KindNotFound:
		out.Code = NotFound
	case client.KindConflict:
		out.Code = Conflict
	case client.KindValidation:
		out.Code = Usage
	case client.KindRetryable, client.KindUnavailable:
		out.Code = Retryable
	case client.KindNetwork:
		out.Code = Network
	default:
		out.Code = General
	}
	return out
}

// JSON is the error object written with --json (stderr) and returned by MCP tools.
type JSON struct {
	Error struct {
		Code      string `json:"code"`
		ExitCode  int    `json:"exit_code"`
		Message   string `json:"message"`
		Hint      string `json:"hint,omitempty"`
		Retryable bool   `json:"retryable"`
		RequestID string `json:"request_id,omitempty"`
	} `json:"error"`
}

// ToJSON builds the JSON error object, with text made safe to print.
func ToJSON(err error) JSON {
	e := From(err)
	var j JSON
	j.Error.Code = Names[e.Code]
	j.Error.ExitCode = e.Code
	j.Error.Message = auth.Printable(e.Error())
	j.Error.Hint = auth.Printable(e.Hint)
	j.Error.Retryable = e.Retryable
	j.Error.RequestID = auth.Printable(e.RequestID)
	return j
}
