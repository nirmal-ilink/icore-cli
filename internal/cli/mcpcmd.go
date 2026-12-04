package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/agentsetup"
	"github.com/nirmal-ilink/icore-cli/internal/core/config"
	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
	"github.com/nirmal-ilink/icore-cli/internal/mcpserver"
)

func newMCPCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run icore as an MCP server for AI agents",
		Long: `Serve iCORE to AI agents over the Model Context Protocol (MCP), with the same
sign-in, profile and iCORE role checks as the CLI.

Read-only tools are always on. --allow-write adds tools that start runs, test
connectors and record review decisions. --allow-destructive adds tools that can
change which records share a master or stop work (bulk decisions, cancel, and
rejected/merged/split decisions); each of those calls also needs confirm: true.
Connector create and delete are never offered over MCP.`,
		Example: `  icore mcp serve
  icore mcp install claude-code
  icore mcp tools --allow-write`,
	}
	cmd.AddCommand(newMCPServeCmd(app), newMCPToolsCmd(app), newMCPConfigCmd(app), newMCPInstallCmd(app))
	return cmd
}

func tierFlags(cmd *cobra.Command, o *mcpserver.Options) {
	cmd.Flags().BoolVar(&o.AllowWrite, "allow-write", false, "enable write tools (start runs, test connectors, record decisions)")
	cmd.Flags().BoolVar(&o.AllowDestructive, "allow-destructive", false, "also enable destructive tools (bulk decisions, cancel, reject/merge/split); implies --allow-write")
}

// ---- serve ----------------------------------------------------------------------

func newMCPServeCmd(app *App) *cobra.Command {
	var o mcpserver.Options
	var httpAddr, logFile string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve MCP on stdio (or local HTTP)",
		Long: `Serve MCP. By default it speaks MCP on stdin/stdout, which is how MCP clients
(Claude Code, Claude Desktop, Cursor, VS Code, Codex) start it; logs go to stderr.

--http serves the streamable HTTP transport on a loopback address only
(127.0.0.1 or ::1). Every request needs "Authorization: Bearer <token>": the
token is ICORE_MCP_TOKEN (at least 32 characters) or a random one, which is
written at start to an owner-only file in the state folder (named on stderr).
Requests that carry an Origin header (browsers) are refused.

Sign in first (icore auth login); the server uses the selected profile's
credential and refreshes it as needed. A project's .icore.toml is ignored: pass
--profile and --domain explicitly.

Guards that do not rely on the agent: destructive calls are confirmed by you in
the client's confirmation prompt (a client that cannot show one cannot make them);
write calls are limited to --write-limit per 10 minutes; with --domain, objects
outside those domains are refused; results are cleaned of invisible characters
and token-shaped strings and capped at 512 KiB. Write calls are logged to stderr
and sent with the user agent "icore-cli/<version> (mcp)"; notes are prefixed
"[via icore mcp]".`,
		Example: `  icore mcp serve
  icore mcp serve --allow-write --profile prod
  icore mcp serve --http 127.0.0.1:8765`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			app.noProjectConfig = true
			if _, _, _, err := app.Config(); err != nil {
				return err
			}
			if o.WriteLimit < 1 || o.WriteLimit > 1000 {
				return Usagef("--write-limit must be between 1 and 1000")
			}
			logw := io.Writer(app.Stderr)
			if logFile != "" {
				f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) // #nosec G304 -- a path the user chose
				if err != nil {
					return &Error{Code: ExitUsage, Message: fmt.Sprintf("--log-file: %v", err)}
				}
				defer f.Close()
				logw = io.MultiWriter(app.Stderr, f)
			}
			if httpAddr != "" {
				return serveMCPHTTP(cmd.Context(), app, o, httpAddr, logw)
			}
			if app.IsInteractive() {
				fmt.Fprintln(app.Stderr, "icore mcp serve speaks MCP on stdin/stdout; an MCP client starts it. Press Ctrl-C to stop.")
			}
			s := newMCPServer(app, o, logw)
			var t mcp.Transport = &mcp.StdioTransport{}
			if app.Stdin != os.Stdin || app.Stdout != os.Stdout {
				t = &mcp.IOTransport{Reader: io.NopCloser(app.Stdin), Writer: nopWriteCloser{app.Stdout}}
			}
			err := s.Run(cmd.Context(), t)
			if err != nil && (errors.Is(err, io.EOF) || cmd.Context().Err() != nil) {
				return nil
			}
			return err
		},
	}
	tierFlags(cmd, &o)
	cmd.Flags().StringVar(&httpAddr, "http", "", "serve streamable HTTP on this loopback address (e.g. 127.0.0.1:8765) instead of stdio")
	cmd.Flags().IntVar(&o.WriteLimit, "write-limit", mcpserver.DefaultWriteLimit, "at most this many write calls per 10 minutes")
	cmd.Flags().StringVar(&logFile, "log-file", "", "also append the server's log lines (clients, write calls) to this file")
	return cmd
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func serveMCPHTTP(ctx context.Context, app *App, o mcpserver.Options, addr string, logw io.Writer) error {
	addr, err := mcpserver.LoopbackAddr(addr)
	if err != nil {
		return err
	}
	token, fromEnv, err := mcpserver.HTTPToken()
	if err != nil {
		return err
	}
	s := newMCPServer(app, o, logw)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s },
		&mcp.StreamableHTTPOptions{SessionTimeout: 30 * time.Minute, MaxRequestBodyBytes: 1 << 20})
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return &Error{Code: ExitError, Message: fmt.Sprintf("cannot listen on %s: %v", addr, err)}
	}
	// No WriteTimeout: streamable HTTP keeps event streams open. Request bodies are
	// small (1 MiB cap), so reads are bounded.
	srv := &http.Server{Handler: mcpserver.HTTPGuard(token, h), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	fmt.Fprintf(app.Stderr, "icore MCP server on http://%s/mcp\n", ln.Addr())
	if fromEnv {
		fmt.Fprintln(app.Stderr, "Bearer token: from ICORE_MCP_TOKEN")
	} else {
		// The token goes to an owner-only file, not to stderr, which MCP clients log.
		dir, err := paths.StateDir()
		if err == nil {
			err = os.MkdirAll(dir, 0o700)
		}
		tokenFile := filepath.Join(dir, "mcp-http-token")
		if err == nil {
			err = writeFileAtomicMode(tokenFile, []byte(token+"\n"), 0o600, true)
		}
		if err != nil {
			_ = ln.Close()
			return fmt.Errorf("writing the bearer token file: %w", err)
		}
		defer os.Remove(tokenFile)
		fmt.Fprintf(app.Stderr, "Bearer token: in %s (readable only by you; removed when the server stops)\n", tokenFile)
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		return nil
	}
}

// ---- tools ----------------------------------------------------------------------

func newMCPToolsCmd(app *App) *cobra.Command {
	var o mcpserver.Options
	cmd := &cobra.Command{
		Use:   "tools",
		Short: "List the MCP tools and which ones a server would enable",
		Long: `List every MCP tool icore offers, its tier (read, write, destructive) and
whether a server started with the same flags would enable it. --json adds each
tool's input and output JSON Schema.`,
		Example: "  icore mcp tools\n  icore mcp tools --allow-write --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			infos := mcpserver.Tools(o)
			return app.print(infos, func(w io.Writer) {
				rows := make([][]string, len(infos))
				for i, t := range infos {
					on := "no"
					if t.Enabled {
						on = "yes"
					}
					rows[i] = []string{t.Name, t.Tier, on, t.Title}
				}
				app.table(w, []string{"TOOL", "TIER", "ENABLED", "TITLE"}, rows)
			})
		},
	}
	tierFlags(cmd, &o)
	return cmd
}

// ---- client configuration ---------------------------------------------------------

// launchSpec is how a client should start the server: this executable (through a
// stable PATH entry when one points at it), `mcp serve`, the chosen tiers and profile.
func (a *App) launchSpec(name string, o mcpserver.Options) (agentsetup.Launch, error) {
	exe, err := agentsetup.StableExecutable()
	if err != nil {
		return agentsetup.Launch{}, err
	}
	args := []string{"mcp", "serve"}
	if o.AllowDestructive {
		args = append(args, "--allow-destructive")
	} else if o.AllowWrite {
		args = append(args, "--allow-write")
	}
	// Always pin the profile: the server must not depend on the directory the client
	// starts it in, or on a later change of the default profile.
	profile := a.G.Profile
	if r, _, _, err := a.Config(); err == nil {
		profile = r.ProfileName
	}
	if profile == "" {
		profile = config.DefaultProfile
	}
	args = append(args, "--profile", profile)
	return agentsetup.Launch{Name: name, Command: exe, Args: args}, nil
}

func newMCPConfigCmd(app *App) *cobra.Command {
	var o mcpserver.Options
	var name string
	cmd := &cobra.Command{
		Use:   "config <client>",
		Short: "Print the MCP configuration for a client",
		Long: `Print what to add to an MCP client's configuration to start icore's MCP
server, for copy and paste. Changes nothing. Clients: ` + strings.Join(agentsetup.ClientNames(), ", ") + `.`,
		Example:   "  icore mcp config claude-desktop\n  icore mcp config cursor --allow-write",
		Args:      cobra.ExactArgs(1),
		ValidArgs: agentsetup.ClientNames(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := agentsetup.CheckServerName(name); err != nil {
				return err
			}
			l, err := app.launchSpec(name, o)
			if err != nil {
				return err
			}
			c, err := agentsetup.ConfigFor(args[0], l)
			if err != nil {
				return err
			}
			return app.print(c, func(w io.Writer) {
				if c.File != "" {
					fmt.Fprintf(w, "# %s\n", c.File)
				}
				fmt.Fprintln(w, c.Snippet)
				fmt.Fprintf(w, "# docs: %s\n", c.Docs)
			})
		},
	}
	tierFlags(cmd, &o)
	cmd.Flags().StringVar(&name, "name", "icore", "the server name in the client's configuration")
	return cmd
}

// ---- install --------------------------------------------------------------------

func newMCPInstallCmd(app *App) *cobra.Command {
	var o mcpserver.Options
	var name string
	var dryRun, force bool
	cmd := &cobra.Command{
		Use:   "install <client>",
		Short: "Add icore's MCP server to a client's configuration",
		Long: `Add icore's MCP server to an MCP client, for your user account:

  claude-code     runs: claude mcp add --scope user --transport stdio icore -- icore mcp serve
  claude-desktop  adds mcpServers.icore to claude_desktop_config.json
  codex           adds [mcp_servers.icore] to ~/.codex/config.toml

The other servers in a configuration file are kept as they are; the file is
backed up first (<file>.bak-<time>). An existing "icore" entry that differs is
replaced only with --force. Restart the client afterwards. For Cursor and VS Code
print the snippet with icore mcp config <client>.`,
		Example:   "  icore mcp install claude-code\n  icore mcp install claude-desktop --allow-write --dry-run",
		Args:      cobra.ExactArgs(1),
		ValidArgs: []string{"claude-code", "claude-desktop", "codex"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := agentsetup.CheckServerName(name); err != nil {
				return err
			}
			l, err := app.launchSpec(name, o)
			if err != nil {
				return err
			}
			res := agentsetup.InstallResult{Client: args[0], Name: name, Command: l.Command, Args: l.Args, DryRun: dryRun}
			switch args[0] {
			case "claude-code":
				err = agentsetup.InstallClaudeCode(cmd.Context(), l, dryRun, force, &res)
			case "claude-desktop":
				res.File = agentsetup.ClaudeDesktopConfigPath()
				err = agentsetup.InstallJSON(res.File, l, dryRun, force, &res)
			case "codex":
				res.File = agentsetup.CodexConfigPath()
				err = agentsetup.InstallCodex(res.File, l, dryRun, force, &res)
			default:
				if _, cerr := agentsetup.ConfigFor(args[0], l); cerr != nil {
					return cerr
				}
				return Usagef("icore cannot edit %s's configuration reliably; print it with: icore mcp config %s", args[0], args[0])
			}
			if err != nil {
				return err
			}
			return app.print(res, func(w io.Writer) {
				switch {
				case dryRun:
					fmt.Fprintf(w, "Would add %q to %s%s. Nothing was changed.\n", name, args[0], inFile(res.File))
				case !res.Changed:
					fmt.Fprintf(w, "%s already has %q configured%s; nothing to change.\n", args[0], name, inFile(res.File))
				default:
					fmt.Fprintf(w, "Added %q to %s%s.\n", name, args[0], inFile(res.File))
					if res.Backup != "" {
						fmt.Fprintf(w, "Backup: %s\n", res.Backup)
					}
					fmt.Fprintln(w, "Restart the client to load it.")
				}
			})
		},
	}
	tierFlags(cmd, &o)
	cmd.Flags().StringVar(&name, "name", "icore", "the server name in the client's configuration")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would change without changing it")
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing entry with the same name")
	return cmd
}

func inFile(f string) string {
	if f == "" {
		return ""
	}
	return " (" + f + ")"
}
