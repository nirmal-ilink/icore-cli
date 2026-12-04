package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
)

// The error contract lives in package errs (shared with the MCP server). These names
// keep the command code short.

// Error is an error with an exit code; see errs.Error.
type Error = errs.Error

// Exit codes; see package errs.
const (
	ExitOK          = errs.OK
	ExitError       = errs.General
	ExitUsage       = errs.Usage
	ExitAuth        = errs.Auth
	ExitNotFound    = errs.NotFound
	ExitConflict    = errs.Conflict
	ExitRetryable   = errs.Retryable
	ExitNetwork     = errs.Network
	ExitInterrupted = errs.Interrupted
)

var codeNames = errs.Names

// Usagef returns a usage error (exit 2).
func Usagef(format string, a ...any) *Error { return errs.Usagef(format, a...) }

// asError converts any error into *Error, defaulting to a general failure.
func asError(err error) *Error { return errs.From(err) }

type jsonError = errs.JSON

// writeErrorColor prints err to w, as JSON when asJSON is set (colouring the prefixes
// when color is set), and returns its exit code.
func writeErrorColor(w io.Writer, err error, asJSON bool, color bool) int {
	j := errs.ToJSON(err)
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(j)
		return j.Error.ExitCode
	}
	fmt.Fprintf(w, "%s %s\n", paint(color, ansiRed, "error:"), j.Error.Message)
	if j.Error.Hint != "" {
		fmt.Fprintf(w, "%s %s\n", paint(color, ansiDim, "hint:"), j.Error.Hint)
	}
	if j.Error.RequestID != "" {
		fmt.Fprintf(w, "%s %s\n", paint(color, ansiDim, "request id:"), j.Error.RequestID)
	}
	return j.Error.ExitCode
}
