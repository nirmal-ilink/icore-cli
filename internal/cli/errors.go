package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

// Exit codes. Documented in README "Exit codes"; changing one is a breaking change.
const (
	ExitOK        = 0
	ExitError     = 1 // general failure
	ExitUsage     = 2 // bad flags, arguments or input
	ExitAuth      = 3 // not signed in, expired, or forbidden
	ExitNotFound  = 4
	ExitConflict  = 5
	ExitRetryable = 6 // rate limited or temporarily unavailable
	ExitNetwork   = 7 // could not reach the server, TLS failure
	// ExitInterrupted follows the shell convention 128 + SIGINT.
	ExitInterrupted = 130
)

// codeNames are the stable machine-readable names used in JSON errors.
var codeNames = map[int]string{
	ExitError:       "error",
	ExitUsage:       "usage",
	ExitAuth:        "auth",
	ExitNotFound:    "not_found",
	ExitConflict:    "conflict",
	ExitRetryable:   "retryable",
	ExitNetwork:     "network",
	ExitInterrupted: "interrupted",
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
	return codeNames[e.Code]
}

func (e *Error) Unwrap() error { return e.Err }

// Usagef returns a usage error (exit 2).
func Usagef(format string, a ...any) *Error {
	return &Error{Code: ExitUsage, Message: fmt.Sprintf(format, a...)}
}

// asError converts any error into *Error, defaulting to a general failure.
func asError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	var ce *client.Error
	if errors.As(err, &ce) {
		return fromClientError(ce)
	}
	return &Error{Code: ExitError, Message: err.Error(), Err: err}
}

type jsonError struct {
	Error struct {
		Code      string `json:"code"`
		ExitCode  int    `json:"exit_code"`
		Message   string `json:"message"`
		Hint      string `json:"hint,omitempty"`
		Retryable bool   `json:"retryable"`
		RequestID string `json:"request_id,omitempty"`
	} `json:"error"`
}

// writeErrorColor prints err to w, as JSON when asJSON is set (colouring the prefixes
// when color is set), and returns its exit code.
func writeErrorColor(w io.Writer, err error, asJSON bool, color bool) int {
	e := asError(err)
	e.Message, e.Hint, e.RequestID = auth.Printable(e.Error()), auth.Printable(e.Hint), auth.Printable(e.RequestID)
	if asJSON {
		var je jsonError
		je.Error.Code = codeNames[e.Code]
		je.Error.ExitCode = e.Code
		je.Error.Message = e.Error()
		je.Error.Hint = e.Hint
		je.Error.Retryable = e.Retryable
		je.Error.RequestID = e.RequestID
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(je)
		return e.Code
	}
	fmt.Fprintf(w, "%s %s\n", paint(color, ansiRed, "error:"), e.Error())
	if e.Hint != "" {
		fmt.Fprintf(w, "%s %s\n", paint(color, ansiDim, "hint:"), e.Hint)
	}
	if e.RequestID != "" {
		fmt.Fprintf(w, "%s %s\n", paint(color, ansiDim, "request id:"), e.RequestID)
	}
	return e.Code
}
