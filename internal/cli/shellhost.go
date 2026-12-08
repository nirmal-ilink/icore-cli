package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/config"
	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
	"github.com/nirmal-ilink/icore-cli/internal/release"
	"github.com/nirmal-ilink/icore-cli/internal/shell"
)

// The interactive session (internal/shell) runs every command as a child process of
// this binary; shellHost gives it the command catalog, the header, local sign-in
// state and real ids to suggest. Its own API calls never print: a background request
// must not write over the prompt.

// shellEnv marks a child process as started by the session, so it never opens a
// session of its own.
const shellEnv = "ICORE_SESSION"

type shellHost struct{ base *App }

// app is a quiet App for one profile: no streams, no prompts.
func (h shellHost) app(profile string) *App {
	no := false
	g := h.base.G
	if profile != "" {
		g.Profile = profile
	}
	return &App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard, G: g, interactive: &no, noProjectConfig: h.base.noProjectConfig}
}

func (h shellHost) Catalog() []shell.Command { return shellCatalog() }

// shellCatalog lists every runnable, visible command with its arguments and flags.
func shellCatalog() []shell.Command {
	root := NewRootCmd(&App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard})
	var out []shell.Command
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" || sub.Name() == "shell" || strings.HasPrefix(sub.Name(), "__") {
				continue
			}
			if sub.Runnable() && sub != root {
				out = append(out, shellCommand(sub))
			}
			walk(sub)
		}
	}
	walk(root)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// mcpClients are the values of <client> (icore mcp install / config).
var mcpClients = map[string][]string{
	"mcp install": {"claude-code", "claude-desktop", "codex"},
	"mcp config":  {"claude-code", "claude-desktop", "codex", "cursor", "vscode"},
}

func shellCommand(c *cobra.Command) shell.Command {
	path := strings.TrimPrefix(c.CommandPath(), "icore ")
	cmd := shell.Command{Path: path, Short: c.Short}
	// Positional arguments from the usage line: <name> not right after a flag.
	fields := strings.Fields(c.Use)
	for i := 1; i < len(fields); i++ {
		f := fields[i]
		if strings.HasPrefix(f, "<") && !strings.HasPrefix(fields[i-1], "-") {
			name := strings.Trim(f, "<>.")
			cmd.Args = append(cmd.Args, shell.Arg{Name: name, Enum: mcpClients[path]})
		}
	}
	add := func(f *pflag.Flag, global bool) {
		if f.Hidden || f.Name == "help" {
			return
		}
		cmd.Flags = append(cmd.Flags, shell.Flag{
			Name: f.Name, Shorthand: f.Shorthand, Usage: f.Usage,
			Bool: f.Value.Type() == "bool", Enum: shell.ParseEnum(f.Usage), Global: global,
		})
	}
	c.LocalFlags().VisitAll(func(f *pflag.Flag) { add(f, false) })
	c.InheritedFlags().VisitAll(func(f *pflag.Flag) { add(f, true) })
	return cmd
}

func (h shellHost) Header(width int, color bool) string {
	info := h.app("").welcomeState()
	info.Shell = true
	st := welcomeStyle{color: color, mode: colorMode()}
	return strings.Join(renderWelcome(info, width, st), "\n") + "\n\n"
}

func (h shellHost) State(profile string) shell.State {
	info := h.app(profile).welcomeState()
	return shell.State{Profile: info.Profile, App: info.App, SignedIn: info.SignedIn, Version: info.Version}
}

func (h shellHost) Profiles() []string {
	f, _, err := config.Load()
	if err != nil || f == nil {
		return nil
	}
	names := make([]string, 0, len(f.Profiles))
	for name := range f.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (h shellHost) api(ctx context.Context, profile string) (*api.API, []string, error) {
	a := h.app(profile)
	r, _, _, err := a.Config()
	if err != nil {
		return nil, nil, err
	}
	client, _, err := a.API(ctx)
	if err != nil {
		return nil, nil, err
	}
	return client, r.Profile.Domains, nil
}

func (h shellHost) Suggestions(ctx context.Context, profile string) (map[string][]shell.Item, error) {
	client, domains, err := h.api(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := map[string][]shell.Item{}
	var errs []error
	if page, err := client.RunsPage(ctx, api.RunFilter{Domains: domains}, 1, 25); err == nil {
		for _, r := range page.Items {
			out["run"] = append(out["run"], runItem(r))
		}
	} else {
		errs = append(errs, err)
	}
	if list, err := client.Connectors(ctx, domains); err == nil {
		for _, c := range list {
			out["connector"] = append(out["connector"], shell.Item{
				Value: c.ID, Label: c.Name, Detail: strings.TrimSpace(c.Type + " · " + shortID(c.ID)),
			})
		}
	} else {
		errs = append(errs, err)
	}
	if list, err := client.Entities(ctx, false, domains); err == nil {
		for _, e := range list {
			detail := shortID(e.ID)
			if e.Domain != "" {
				detail = e.Domain + " · " + detail
			}
			out["entity"] = append(out["entity"], shell.Item{Value: e.ID, Label: e.Name, Detail: detail})
		}
	} else {
		errs = append(errs, err)
	}
	if len(errs) == 3 {
		return nil, errors.Join(errs...)
	}
	return out, nil
}

func runItem(r api.Run) shell.Item {
	what := r.EntityName
	if what == "" {
		what = "connector " + shortID(r.ConnectorID)
	}
	detail := what
	if t, err := time.Parse(time.RFC3339, r.StartedAt); err == nil {
		detail += " · " + ago(time.Since(t))
	}
	return shell.Item{Value: r.ID, Label: shortID(r.ID) + "  " + r.Status, Detail: detail}
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func shortID(id string) string {
	if len(id) > 8 && strings.Count(id, "-") >= 4 {
		return id[:8]
	}
	return id
}

func (h shellHost) RunStatus(ctx context.Context, profile, id string) (string, bool, error) {
	client, _, err := h.api(ctx, profile)
	if err != nil {
		return "", false, err
	}
	run, err := client.Run(ctx, id)
	if err != nil {
		return "", false, err
	}
	return run.Status, run.Terminal(), nil
}

func (h shellHost) LatestRun(ctx context.Context, profile string) (shell.Item, error) {
	client, domains, err := h.api(ctx, profile)
	if err != nil {
		return shell.Item{}, err
	}
	page, err := client.RunsPage(ctx, api.RunFilter{Mine: true, Domains: domains}, 1, 1)
	if err != nil || len(page.Items) == 0 {
		return shell.Item{}, err
	}
	return runItem(page.Items[0]), nil
}

// wantsShell reports whether bare icore should open the session: on a terminal (both
// ways), not in machine output mode, and not inside a session already.
func (a *App) wantsShell() bool {
	return isTerminal(a.Stdout) && isTerminal(a.Stdin) && !a.machine() && os.Getenv(shellEnv) == ""
}

// runShell opens the interactive session.
func (a *App) runShell(ctx context.Context) error {
	if os.Getenv(shellEnv) != "" {
		return &Error{Code: ExitUsage, Message: "you are already in an icore session"}
	}
	if !isTerminal(a.Stdin) || !isTerminal(a.Stdout) {
		return &Error{Code: ExitUsage, Message: "icore shell needs a terminal", Hint: "run single commands in scripts, e.g. icore run list --json"}
	}
	exe, err := release.Executable()
	if err != nil {
		if exe, err = os.Executable(); err != nil {
			return &Error{Code: ExitError, Message: "cannot find the icore binary: " + err.Error()}
		}
	}
	width := 80
	if f, ok := a.Stdout.(*os.File); ok {
		if cols, _, err := term.GetSize(int(f.Fd())); err == nil && cols > 0 {
			width = cols
		}
	}
	history := ""
	if dir, err := paths.StateDir(); err == nil {
		history = filepath.Join(dir, "shell_history")
	}
	env := append(os.Environ(), shellEnv+"=1", "ICORE_NO_UPDATE_NOTIFIER=1")
	// The session runs until you leave it: Ctrl-C while a command runs belongs to the
	// command, so the session must not inherit the cancellation of the first Ctrl-C.
	return shell.Run(context.WithoutCancel(ctx), shell.Options{
		Host:        shellHost{base: a},
		Profile:     a.G.Profile,
		Executable:  exe,
		Env:         env,
		HistoryPath: history,
		Stdin:       a.Stdin,
		Stdout:      a.Stdout,
		Color:       a.colorOn(a.Stdout),
		Width:       width,
	})
}

func newShellCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "shell",
		Short: "Open the interactive session (what icore on its own opens)",
		Long: `Open icore's interactive session in this terminal: one continuous session where
you type commands into a prompt that stays put.

  /        every command in a menu, filtered as you type
  Tab      complete a command, flag, value or a real run, connector or entity id
  @        mention a run, connector or entity anywhere in a line
  ↑ Ctrl-R earlier commands; history is kept between sessions (owner-only file,
           lines that look like they carry a secret are never stored)

Session commands: /use run <id> pins an id that commands then get (--run, <run-id>),
/watch tells you when a run finishes while you carry on, /profile and /output
switch profile and output format, /context shows it all. Press ? for every key.

Each command runs exactly as it would on its own, in a child process with the
terminal, so output, confirmations and Ctrl-C behave the same. Ctrl-D or /exit
leaves. icore on its own opens the session on a terminal; scripts and pipes still
get the help.`,
		Example: `  icore
  icore shell --profile staging`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return app.runShell(cmd.Context())
		},
	}
}
