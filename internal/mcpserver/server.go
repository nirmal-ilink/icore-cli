// Package mcpserver is icore's Model Context Protocol server: a curated set of iCORE
// tools for AI agents, with guards that do not rely on the agent.
//
// Layout:
//
//	server.go   Host, the package's only dependency on the CLI, and small helpers
//	catalog.go  the tools: schemas, tiers, handlers, and New / Tools
//	guard.go    human confirmation, write limit, domain scope, result cleaning
//	http.go     the loopback streamable-HTTP transport: address check, token, guard
//
// Tools run against the same core library and sign-in as the CLI, through Host, so
// an agent can do what the signed-in user's iCORE role allows and no more. Tiers:
// read (always), write (Options.AllowWrite), destructive (Options.AllowDestructive,
// plus confirm: true and the human's yes in the client's confirmation prompt).
package mcpserver

import (
	"context"
	"strings"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
)

// Host gives the server its iCORE connection. The CLI implements it with the
// selected profile and stored sign-in; tests implement it with a fake.
type Host interface {
	// API returns an authenticated client, or an *errs.Error (for example "not signed
	// in", exit code 3) that the calling tool reports to the agent.
	API(ctx context.Context) (*api.API, *auth.Source, error)
	// Profile names the profile in use, its app and its domain scope.
	Profile() Profile
}

// Profile is what icore_whoami reports and what domain checks use.
type Profile struct {
	Name    string
	AppURL  string
	Domains []string
}

// slicePage returns one page of an in-memory list and the list's length.
func slicePage[T any](items []T, limit, page int) ([]T, int) {
	total := len(items)
	start := (page - 1) * limit
	if start >= total {
		return []T{}, total
	}
	end := start + limit
	if end > total {
		end = total
	}
	return items[start:end], total
}

func validate(f api.AuditFilter) error {
	if err := f.Validate(); err != nil {
		return errs.Usagef("%v", err)
	}
	return nil
}

func oneOf(v string, set ...string) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
