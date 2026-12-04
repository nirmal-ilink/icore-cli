package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/config"
	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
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

func tierFlags(cmd *cobra.Command, o *mcpOptions) {
	cmd.Flags().BoolVar(&o.allowWrite, "allow-write", false, "enable write tools (start runs, test connectors, record decisions)")
	cmd.Flags().BoolVar(&o.allowDestructive, "allow-destructive", false, "also enable destructive tools (bulk decisions, cancel, reject/merge/split); implies --allow-write")
}

// ---- serve ----------------------------------------------------------------------

func newMCPServeCmd(app *App) *cobra.Command {
	var o mcpOptions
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
			if o.writeLimit < 1 || o.writeLimit > 1000 {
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
	cmd.Flags().IntVar(&o.writeLimit, "write-limit", defaultWriteLimit, "at most this many write calls per 10 minutes")
	cmd.Flags().StringVar(&logFile, "log-file", "", "also append the server's log lines (clients, write calls) to this file")
	return cmd
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// loopbackAddr accepts only loopback listen addresses.
func loopbackAddr(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", Usagef("--http must be host:port, e.g. 127.0.0.1:8765")
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", Usagef("--http must be a loopback address (127.0.0.1 or ::1); icore does not serve MCP on the network")
	}
	return net.JoinHostPort(ip.String(), port), nil
}

func mcpHTTPToken() (string, bool, error) {
	if t := os.Getenv("ICORE_MCP_TOKEN"); t != "" {
		if len(t) < 32 {
			return "", false, Usagef("ICORE_MCP_TOKEN must be at least 32 characters")
		}
		return t, true, nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(b), false, nil
}

// mcpHTTPGuard enforces the bearer token, refuses browser (Origin) requests and serves only /mcp.
func mcpHTTPGuard(token string, next http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Origin") != "" {
			http.Error(w, "browser requests are not allowed", http.StatusForbidden)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="icore-mcp"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func serveMCPHTTP(ctx context.Context, app *App, o mcpOptions, addr string, logw io.Writer) error {
	addr, err := loopbackAddr(addr)
	if err != nil {
		return err
	}
	token, fromEnv, err := mcpHTTPToken()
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
	srv := &http.Server{Handler: mcpHTTPGuard(token, h), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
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
	var o mcpOptions
	cmd := &cobra.Command{
		Use:   "tools",
		Short: "List the MCP tools and which ones a server would enable",
		Long: `List every MCP tool icore offers, its tier (read, write, destructive) and
whether a server started with the same flags would enable it. --json adds each
tool's input and output JSON Schema.`,
		Example: "  icore mcp tools\n  icore mcp tools --allow-write --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			infos := mcpToolInfos(app, o)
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

// mcpClients are the clients icore knows how to configure. install is true only where
// the configuration location and format are documented by the client's vendor.
var mcpClients = []struct {
	name, label, doc string
	install          bool
}{
	{"claude-code", "Claude Code", "https://code.claude.com/docs/en/mcp", true},
	{"claude-desktop", "Claude Desktop", "https://modelcontextprotocol.io/docs/develop/connect-local-servers", true},
	{"codex", "OpenAI Codex", "https://developers.openai.com/codex/mcp", true},
	{"cursor", "Cursor", "https://cursor.com/docs", false},
	{"vscode", "VS Code (GitHub Copilot)", "https://code.visualstudio.com/docs/copilot/chat/mcp-servers", false},
}

func clientNames() []string {
	out := make([]string, len(mcpClients))
	for i, c := range mcpClients {
		out[i] = c.name
	}
	return out
}

type mcpLaunch struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// launchSpec is how a client should start the server: this executable (through a
// stable PATH entry when one points at it), `mcp serve`, the chosen tiers and profile.
func (a *App) launchSpec(name string, o mcpOptions) (mcpLaunch, error) {
	exe, err := stableExecutable()
	if err != nil {
		return mcpLaunch{}, err
	}
	args := []string{"mcp", "serve"}
	if o.allowDestructive {
		args = append(args, "--allow-destructive")
	} else if o.allowWrite {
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
	return mcpLaunch{Name: name, Command: exe, Args: args}, nil
}

// stableExecutable prefers the `icore` found on PATH when it is this same binary
// (Homebrew's Cellar path changes on every upgrade; the bin link does not).
func stableExecutable() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	selfReal, err := filepath.EvalSymlinks(self)
	if err != nil {
		selfReal = self
	}
	if onPath, err := exec.LookPath("icore"); err == nil {
		if abs, err := filepath.Abs(onPath); err == nil {
			if real, err := filepath.EvalSymlinks(abs); err == nil && sameFile(real, selfReal) {
				return abs, nil
			}
		}
	}
	return selfReal, nil
}

func sameFile(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

type mcpClientConfig struct {
	Client  string `json:"client"`
	File    string `json:"file,omitempty"`
	Command string `json:"command,omitempty"`
	Snippet string `json:"snippet"`
	Docs    string `json:"docs"`
}

func clientConfig(client string, l mcpLaunch) (mcpClientConfig, error) {
	var doc string
	for _, c := range mcpClients {
		if c.name == client {
			doc = c.doc
		}
	}
	if doc == "" {
		return mcpClientConfig{}, Usagef("unknown client %q (clients: %s)", client, strings.Join(clientNames(), ", "))
	}
	entry := map[string]any{"command": l.Command, "args": l.Args}
	out := mcpClientConfig{Client: client, Docs: doc}
	switch client {
	case "claude-code":
		out.Command = shellJoin(append([]string{"claude", "mcp", "add", "--scope", "user", "--transport", "stdio", l.Name, "--", l.Command}, l.Args...), runtime.GOOS == "windows")
		out.Snippet = out.Command
	case "claude-desktop":
		out.File = claudeDesktopConfigPath()
		out.Snippet = jsonSnippet(map[string]any{"mcpServers": map[string]any{l.Name: entry}})
	case "cursor":
		out.File = "~/.cursor/mcp.json (global) or .cursor/mcp.json (project); see Cursor's MCP docs"
		out.Snippet = jsonSnippet(map[string]any{"mcpServers": map[string]any{l.Name: entry}})
	case "vscode":
		out.File = ".mcp.json in the workspace root, or your Copilot MCP configuration"
		out.Snippet = jsonSnippet(map[string]any{"mcpServers": map[string]any{l.Name: map[string]any{"type": "stdio", "command": l.Command, "args": l.Args}}})
	case "codex":
		out.File = codexConfigPath()
		out.Snippet = codexSnippet(l)
	}
	return out, nil
}

func jsonSnippet(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func tomlString(s string) string {
	b, _ := json.Marshal(s) // a JSON string is a valid TOML basic string
	return string(b)
}

func codexSnippet(l mcpLaunch) string {
	args := make([]string, len(l.Args))
	for i, a := range l.Args {
		args[i] = tomlString(a)
	}
	return fmt.Sprintf("[mcp_servers.%s]\ncommand = %s\nargs = [%s]\n", l.Name, tomlString(l.Command), strings.Join(args, ", "))
}

// shellJoin quotes words for pasting into a POSIX shell, or into PowerShell (where a
// single quote inside single quotes is doubled).
func shellJoin(words []string, powershell bool) string {
	out := make([]string, len(words))
	for i, w := range words {
		if w != "" && strings.IndexFunc(w, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@", r))
		}) < 0 {
			out[i] = w
			continue
		}
		if powershell {
			out[i] = "'" + strings.ReplaceAll(w, "'", "''") + "'"
		} else {
			out[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	s := strings.Join(out, " ")
	if powershell && strings.HasPrefix(out[0], "'") {
		s = "& " + s // a quoted command needs the call operator
	}
	return s
}

func claudeDesktopConfigPath() string {
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "Claude", "claude_desktop_config.json")
		}
	case "darwin":
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, "Library", "Application Support", "Claude", "claude_desktop_config.json")
		}
	default:
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, ".config", "Claude", "claude_desktop_config.json")
		}
	}
	return ""
}

func codexConfigPath() string {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return filepath.Join(d, "config.toml")
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".codex", "config.toml")
	}
	return ""
}

func newMCPConfigCmd(app *App) *cobra.Command {
	var o mcpOptions
	var name string
	cmd := &cobra.Command{
		Use:   "config <client>",
		Short: "Print the MCP configuration for a client",
		Long: `Print what to add to an MCP client's configuration to start icore's MCP
server, for copy and paste. Changes nothing. Clients: ` + strings.Join(clientNames(), ", ") + `.`,
		Example:   "  icore mcp config claude-desktop\n  icore mcp config cursor --allow-write",
		Args:      cobra.ExactArgs(1),
		ValidArgs: clientNames(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkServerName(name); err != nil {
				return err
			}
			l, err := app.launchSpec(name, o)
			if err != nil {
				return err
			}
			c, err := clientConfig(args[0], l)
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

func checkServerName(n string) error {
	if n == "" || len(n) > 64 {
		return Usagef("--name must be 1 to 64 characters")
	}
	for i, r := range n {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alnum && (i == 0 || (r != '-' && r != '_')) {
			return Usagef("--name may use letters, digits, '-' and '_', and must start with a letter or digit")
		}
	}
	return nil
}

// ---- install --------------------------------------------------------------------

type mcpInstallResult struct {
	Client  string   `json:"client"`
	Name    string   `json:"name"`
	File    string   `json:"file,omitempty"`
	Backup  string   `json:"backup,omitempty"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Changed bool     `json:"changed"`
	DryRun  bool     `json:"dry_run"`
}

func newMCPInstallCmd(app *App) *cobra.Command {
	var o mcpOptions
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
			if err := checkServerName(name); err != nil {
				return err
			}
			l, err := app.launchSpec(name, o)
			if err != nil {
				return err
			}
			res := mcpInstallResult{Client: args[0], Name: name, Command: l.Command, Args: l.Args, DryRun: dryRun}
			switch args[0] {
			case "claude-code":
				err = installClaudeCode(cmd.Context(), app, l, dryRun, force, &res)
			case "claude-desktop":
				res.File = claudeDesktopConfigPath()
				err = installJSONServer(res.File, l, dryRun, force, &res)
			case "codex":
				res.File = codexConfigPath()
				err = installCodex(res.File, l, dryRun, force, &res)
			default:
				if _, cerr := clientConfig(args[0], l); cerr != nil {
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

func installClaudeCode(ctx context.Context, app *App, l mcpLaunch, dryRun, force bool, res *mcpInstallResult) error {
	claude, err := exec.LookPath("claude")
	if err != nil {
		return &Error{Code: ExitError, Message: "the claude command was not found on PATH", Hint: "install Claude Code, or print the command with: icore mcp config claude-code"}
	}
	// Run claude from the home folder, so a project's .mcp.json in the current
	// directory plays no part.
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	run := func(args ...string) ([]byte, error) {
		// #nosec G204 -- claude comes from PATH; arguments are fixed words, a checked
		// name, this executable's path and icore's own flags; no shell is involved.
		c := exec.CommandContext(ctx, claude, args...)
		c.Dir = home
		return c.CombinedOutput()
	}
	// `claude mcp get` only reads (it also health-checks the server it finds).
	var old *mcpLaunch
	if out, err := run("mcp", "get", l.Name); err == nil {
		cur := parseClaudeGet(string(out))
		if cur != nil && cur.Command == l.Command && strings.Join(cur.Args, " ") == strings.Join(l.Args, " ") {
			return nil // already configured the same way
		}
		if !strings.Contains(string(out), "Scope: User") {
			return &Error{Code: ExitConflict, Message: fmt.Sprintf("Claude Code has a project or local MCP server named %q", l.Name), Hint: "pass --name to add icore under another name"}
		}
		if !force {
			return &Error{Code: ExitConflict, Message: fmt.Sprintf("Claude Code already has an MCP server named %q", l.Name), Hint: "pass --force to replace it, or --name to add another"}
		}
		old = cur
		if dryRun {
			res.Changed = true
			return nil
		}
		if out, err := run("mcp", "remove", "--scope", "user", l.Name); err != nil {
			return &Error{Code: ExitError, Message: "claude mcp remove failed: " + auth.Printable(strings.TrimSpace(string(out)))}
		}
	}
	if dryRun {
		res.Changed = true
		return nil
	}
	add := func(x mcpLaunch) ([]byte, error) {
		return run(append([]string{"mcp", "add", "--scope", "user", "--transport", "stdio", x.Name, "--", x.Command}, x.Args...)...)
	}
	if out, err := add(l); err != nil {
		msg := "claude mcp add failed: " + auth.Printable(strings.TrimSpace(string(out)))
		if old != nil {
			old.Name = l.Name
			if _, rerr := add(*old); rerr != nil {
				msg += fmt.Sprintf("; restoring the previous %q entry also failed: re-add it with claude mcp add", l.Name)
			} else {
				msg += fmt.Sprintf("; the previous %q entry was restored", l.Name)
			}
		}
		return &Error{Code: ExitError, Message: msg}
	}
	res.Changed = true
	return nil
}

// parseClaudeGet reads the Command and Args lines of `claude mcp get` output.
func parseClaudeGet(out string) *mcpLaunch {
	var l mcpLaunch
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(t, "Command: "); ok {
			l.Command = v
		}
		if v, ok := strings.CutPrefix(t, "Args: "); ok {
			l.Args = strings.Fields(v)
		}
	}
	if l.Command == "" {
		return nil
	}
	return &l
}

// installJSONServer sets {"mcpServers": {name: {command, args}}} in a JSON file. The
// rest of the file keeps its key order and exact values (numbers are not re-parsed).
func installJSONServer(path string, l mcpLaunch, dryRun, force bool, res *mcpInstallResult) error {
	if path == "" {
		return &Error{Code: ExitError, Message: "cannot find the client's configuration directory"}
	}
	old, err := readConfigFile(path)
	if err != nil {
		return err
	}
	invalid := func(why string) error {
		return &Error{Code: ExitError, Message: fmt.Sprintf("%s: %s; icore will not change it", path, why), Hint: "fix the file, or add the snippet from: icore mcp config"}
	}
	doc := orderedObject{}
	if t := strings.TrimSpace(string(old)); t != "" && t != "null" {
		if doc, err = parseOrderedObject([]byte(t)); err != nil {
			return invalid("not a JSON object (" + err.Error() + ")")
		}
	}
	servers := orderedObject{}
	if raw, ok := doc.get("mcpServers"); ok && strings.TrimSpace(string(raw)) != "null" {
		if servers, err = parseOrderedObject(raw); err != nil {
			return invalid("mcpServers is not an object")
		}
	}
	entry, _ := json.Marshal(map[string]any{"command": l.Command, "args": l.Args})
	if cur, ok := servers.get(l.Name); ok {
		if jsonSame(cur, entry) {
			return nil
		}
		if !force {
			return &Error{Code: ExitConflict, Message: fmt.Sprintf("%s already has an MCP server named %q", path, l.Name), Hint: "pass --force to replace it, or --name to add another"}
		}
	}
	res.Changed = true
	if dryRun {
		return nil
	}
	servers.set(l.Name, entry)
	doc.set("mcpServers", servers.marshal())
	var out bytes.Buffer
	if err := json.Indent(&out, doc.marshal(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return replaceConfigFile(path, old, out.Bytes(), res)
}

// orderedObject is a JSON object whose members keep their order and raw values.
type orderedObject []struct {
	key string
	val json.RawMessage
}

func parseOrderedObject(b []byte) (orderedObject, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("expected an object")
	}
	var o orderedObject
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		o = append(o, struct {
			key string
			val json.RawMessage
		}{k, v})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after the object")
	}
	return o, nil
}

func (o orderedObject) get(k string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.key == k {
			return m.val, true
		}
	}
	return nil, false
}

func (o *orderedObject) set(k string, v json.RawMessage) {
	for i := range *o {
		if (*o)[i].key == k {
			(*o)[i].val = v
			return
		}
	}
	*o = append(*o, struct {
		key string
		val json.RawMessage
	}{k, v})
}

func (o orderedObject) marshal() json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(m.key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(m.val)
	}
	b.WriteByte('}')
	return b.Bytes()
}

func jsonSame(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// installCodex appends an [mcp_servers.<name>] table to Codex's config.toml. The rest
// of the file is kept byte for byte. The file is parsed first: an existing entry in
// any TOML form is found, and a file that does not parse is left alone.
func installCodex(path string, l mcpLaunch, dryRun, force bool, res *mcpInstallResult) error {
	if path == "" {
		return &Error{Code: ExitError, Message: "cannot find the Codex configuration directory"}
	}
	old, err := readConfigFile(path)
	if err != nil {
		return err
	}
	var doc map[string]any
	if _, err := toml.Decode(string(old), &doc); err != nil {
		return &Error{Code: ExitError, Message: fmt.Sprintf("%s is not valid TOML (%v); icore will not change it", path, err), Hint: "fix it, or add the table from: icore mcp config codex"}
	}
	if servers, ok := doc["mcp_servers"].(map[string]any); ok {
		if cur, ok := servers[l.Name]; ok {
			if m, ok := cur.(map[string]any); ok && m["command"] == l.Command && fmt.Sprint(m["args"]) == fmt.Sprint(toAnySlice(l.Args)) {
				return nil
			}
			return &Error{Code: ExitConflict, Message: fmt.Sprintf("%s already has mcp_servers.%s", path, l.Name),
				Hint: "edit it by hand (icore mcp config codex prints the table), or pass --name to add another"}
		}
	} else if _, ok := doc["mcp_servers"]; ok {
		return &Error{Code: ExitError, Message: fmt.Sprintf("%s: mcp_servers is not a table; icore will not change it", path)}
	}
	_ = force // an existing TOML entry is never rewritten in place
	res.Changed = true
	if dryRun {
		return nil
	}
	text := string(old)
	var b strings.Builder
	b.WriteString(text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		b.WriteString("\n")
	}
	if text != "" {
		b.WriteString("\n")
	}
	b.WriteString(codexSnippet(l))
	var check map[string]any
	if _, err := toml.Decode(b.String(), &check); err != nil {
		return &Error{Code: ExitError, Message: fmt.Sprintf("adding the table would make %s invalid (%v); nothing was changed", path, err)}
	}
	return replaceConfigFile(path, old, []byte(b.String()), res)
}

func toAnySlice(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

const (
	maxClientConfig = 4 << 20
	keepBackups     = 5
)

func readConfigFile(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, &Error{Code: ExitError, Message: fmt.Sprintf("%s is not a regular file (a link?); icore will not change it", path)}
	}
	if fi.Size() > maxClientConfig {
		return nil, &Error{Code: ExitError, Message: fmt.Sprintf("%s is larger than 4 MiB; icore will not change it", path)}
	}
	return os.ReadFile(path) // #nosec G304 -- the client's documented config file, checked above to be a regular file
}

// replaceConfigFile backs up the old file (if any, with its permissions) and writes
// the new one atomically, keeping the old file's permissions. Only the newest
// keepBackups backups icore made are kept: they can hold other servers' secrets.
func replaceConfigFile(path string, old, data []byte, res *mcpInstallResult) error {
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
		base := path + ".bak-" + time.Now().UTC().Format("20060102T150405Z")
		backup := base
		for i := 1; ; i++ {
			if _, err := os.Lstat(backup); errors.Is(err, os.ErrNotExist) {
				break
			}
			if i > 100 {
				return fmt.Errorf("backing up %s: too many backups at this time", path)
			}
			backup = fmt.Sprintf("%s-%d", base, i)
		}
		if err := writeFileAtomicMode(backup, old, mode, false); err != nil {
			return fmt.Errorf("backing up %s: %w", path, err)
		}
		res.Backup = backup
		pruneBackups(path)
	} else if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomicMode(path, data, mode, true)
}

func pruneBackups(path string) {
	matches, err := filepath.Glob(path + ".bak-*")
	if err != nil || len(matches) <= keepBackups {
		return
	}
	sort.Strings(matches) // timestamps sort in time order
	for _, m := range matches[:len(matches)-keepBackups] {
		if fi, err := os.Lstat(m); err == nil && fi.Mode().IsRegular() {
			_ = os.Remove(m)
		}
	}
}
