package cli

import (
	"context"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/mcpserver"
)

// cliHost connects the MCP server to the CLI's profile and sign-in.
type cliHost struct{ app *App }

func (h cliHost) API(ctx context.Context) (*api.API, *auth.Source, error) { return h.app.API(ctx) }

func (h cliHost) Profile() mcpserver.Profile {
	r, _, _, err := h.app.Config()
	if err != nil {
		return mcpserver.Profile{}
	}
	return mcpserver.Profile{Name: r.ProfileName, AppURL: r.Profile.AppURL, Domains: r.Profile.Domains}
}

// newMCPServer builds the MCP server for this invocation's profile.
func newMCPServer(app *App, opts mcpserver.Options, log io.Writer) *mcp.Server {
	opts.Verbose = opts.Verbose || app.Verbose
	return mcpserver.New(cliHost{app}, opts, log)
}
