// Package api holds typed calls to iCORE's HTTP API. The CLI and the MCP server both
// use these, so every iCORE capability is implemented once.
package api

import (
	"context"
	"net/http"

	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

// SupportedMeVersion is the /api/me response version this build understands.
const SupportedMeVersion = 1

// API wraps a client for one iCORE deployment.
type API struct {
	C *client.Client
}

// Me is GET /api/me: the caller as iCORE sees them.
type Me struct {
	APIVersion       int             `json:"apiVersion"`
	Email            string          `json:"email"`
	DisplayName      string          `json:"displayName"`
	Role             string          `json:"role"`
	Pages            []string        `json:"pages"`
	CanReviewMatches bool            `json:"canReviewMatches"`
	Flags            map[string]bool `json:"flags"`
	Platform         string          `json:"platform"`
	AppVersion       string          `json:"appVersion"`
	RequestID        string          `json:"requestId"`
}

// Me returns the signed-in caller.
func (a *API) Me(ctx context.Context) (*Me, *client.Response, error) {
	var me Me
	res, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/me"}, &me)
	if err != nil {
		return nil, res, err
	}
	return &me, res, nil
}

// Domain is one entry of GET /api/domain-scope.
type Domain struct {
	Domain     string `json:"domain"`
	Entities   int    `json:"entities"`
	Connectors int    `json:"connectors"`
}

// Domains lists the domains that hold entities or connectors.
func (a *API) Domains(ctx context.Context) ([]Domain, error) {
	var body struct {
		Domains []Domain `json:"domains"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/domain-scope"}, &body); err != nil {
		return nil, err
	}
	return body.Domains, nil
}
