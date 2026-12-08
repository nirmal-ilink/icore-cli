// Package cli is the command layer: it parses flags, calls the core library and
// prints results. It holds no iCORE logic of its own.
//
// Commands, one file per group:
//
//	auth.go initcmd.go configcmd.go doctor.go     sign-in, setup, settings, diagnostics
//	connector.go run.go entity.go review.go       the iCORE workflow (entity.go also has golden)
//	insights.go                                   metrics, audit, domains
//	mcpcmd.go mcphost.go skillcmd.go              AI agents (server in internal/mcpserver)
//	schemacmd.go referencecmd.go topics.go        machine-readable reference, help topics
//	version.go upgrade.go uninstall*.go           the binary itself
//
// Shared plumbing:
//
//	root.go      the command tree, global flags, Execute
//	runtime.go   configuration, HTTP client, sign-in: App.API
//	output.go    table / json / yaml / jsonl; color*.go
//	kit.go       paging, prompts, id checks, spinners
//	contract.go  the Go type each command prints with --json (pinned by docs/json)
//	errors.go    exit codes (internal/core/errs) and error printing
//	deprecate.go deprecation warnings (docs/versioning.md)
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
	"github.com/nirmal-ilink/icore-cli/internal/core/config"
	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
	"github.com/nirmal-ilink/icore-cli/internal/release"
)

// App carries the streams and global options shared by every command.
type App struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	JSON    bool
	Yes     bool
	NoColor bool
	Quiet   bool
	Verbose bool
	G       Globals

	rt rtState
	// noProjectConfig ignores .icore.toml (set by mcp serve).
	noProjectConfig bool
	// projectNoted is set once the "profile from .icore.toml" note was printed.
	projectNoted bool
	// interactive overrides terminal detection in tests.
	interactive *bool
}

// IsInteractive reports whether both stdin and stderr are terminals, so prompting is allowed.
func (a *App) IsInteractive() bool {
	if a.interactive != nil {
		return *a.interactive
	}
	return isTerminal(a.Stdin) && isTerminal(a.Stderr)
}

func isTerminal(v any) bool {
	f, ok := v.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// Confirm asks a yes/no question on stderr. In a non-interactive session it fails
// with a usage error telling the caller to pass --yes.
func (a *App) Confirm(question string) error {
	if a.Yes {
		return nil
	}
	if !a.IsInteractive() {
		return &Error{Code: ExitUsage, Message: "confirmation required in a non-interactive session", Hint: "re-run with --yes to proceed"}
	}
	fmt.Fprintf(a.Stderr, "%s [y/N]: ", question)
	var answer string
	_, _ = fmt.Fscanln(a.Stdin, &answer)
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return &Error{Code: ExitError, Message: "cancelled"}
}

// NewRootCmd builds the full command tree.
func NewRootCmd(app *App) *cobra.Command {
	root := &cobra.Command{
		Use:   "icore",
		Short: "Work with iCORE entity resolution from the command line",
		Long: `icore is the command-line tool for iCORE, iLink's entity resolution platform.

It talks to your iCORE deployment's API with your own identity, so it can do what
your iCORE role allows: connect sources, run pipelines, review matches and read
golden records.

Run icore on its own in a terminal to open the interactive session: one
continuous session with a "/" command menu, Tab completion of real ids, pinned
context and history (see icore shell --help).`,
		Example: `  icore version
  icore upgrade
  icore version --json`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       buildinfo.Version,
	}
	// Bare icore: the interactive session on a terminal, the help everywhere else
	// (scripts, pipes and --json see exactly what they saw before).
	root.RunE = func(cmd *cobra.Command, _ []string) error {
		switch {
		case app.wantsShell():
			return app.runShell(cmd.Context())
		case isTerminal(app.Stdout) && !app.machine() && os.Getenv(shellEnv) == "":
			app.showWelcome(app.Stdout)
			return nil
		}
		return cmd.Help()
	}
	root.SetIn(app.Stdin)
	root.SetOut(app.Stdout)
	root.SetErr(app.Stderr)
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		warnDeprecated(app.Stderr, cmd)
		return nil
	}
	root.SetVersionTemplate("icore {{.Version}}\n")

	pf := root.PersistentFlags()
	pf.BoolVar(&app.JSON, "json", false, "print machine-readable JSON (also for errors)")
	pf.BoolVarP(&app.Yes, "yes", "y", false, "do not ask for confirmation")
	pf.BoolVar(&app.NoColor, "no-color", false, "no colour (also NO_COLOR=1 or TERM=dumb; colour is only used on terminals)")
	pf.StringVarP(&app.G.Profile, "profile", "p", "", "profile to use (env ICORE_PROFILE)")
	pf.StringVar(&app.G.AppURL, "app-url", "", "iCORE app URL (env ICORE_APP_URL)")
	pf.StringVar(&app.G.Host, "host", "", "Databricks workspace URL for sign-in (env ICORE_HOST)")
	pf.StringVarP(&app.G.Output, "output", "o", "", "output format: table, json, yaml or jsonl (env ICORE_OUTPUT)")
	pf.StringVar(&app.G.CACert, "ca-cert", "", "PEM file with extra CA certificates (env ICORE_CA_CERT)")
	pf.StringSliceVar(&app.G.Domains, "domain", nil, "limit to these domains (repeatable; env ICORE_DOMAINS)")
	pf.BoolVar(&app.G.Debug, "debug", false, "like --verbose, plus headers and bodies (secrets and tokens redacted, bodies truncated)")
	pf.BoolVarP(&app.Quiet, "quiet", "q", false, "print only ids, one per line (lists), and no hints")
	pf.BoolVarP(&app.Verbose, "verbose", "v", false, "log one line per request to stderr (method, URL, status, time, request id)")

	root.AddCommand(
		newVersionCmd(app),
		newUpgradeCmd(app),
		newUninstallCmd(app),
		newAuthCmd(app),
		newConfigCmd(app),
		newInitCmd(app),
		newDoctorCmd(app),
		newConnectorCmd(app),
		newRunCmd(app),
		newEntityCmd(app),
		newGoldenCmd(app),
		newPairCmd(app),
		newReviewCmd(app),
		newMetricsCmd(app),
		newAuditCmd(app),
		newDomainCmd(app),
		newMCPCmd(app),
		newSkillCmd(app),
		newSchemaCmd(app),
		newShellCmd(app),
	)
	root.AddCommand(newHelpTopics()...)
	root.SuggestionsMinimumDistance = 2
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &Error{Code: ExitUsage, Message: err.Error()}
	})
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	release.CleanupOld()
	defer restoreConsoleModes()
	app := &App{Stdin: stdin, Stdout: stdout, Stderr: stderr}
	root := NewRootCmd(app)
	root.SetArgs(args)

	var notifier *release.Notifier
	if isTerminal(stderr) && !skipsNotice(args) && updateCheckEnabled() {
		if dir, err := paths.StateDir(); err == nil {
			notifier = release.StartNotifier(dir, buildinfo.Version, release.NewClient(dir, notifierHTTP()))
		}
	}

	err := root.ExecuteContext(ctx)
	code := ExitOK
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			err = &Error{Code: ExitInterrupted, Message: "interrupted"}
		} else if isUnknownCommand(err) {
			err = &Error{Code: ExitUsage, Message: err.Error(), Hint: "run 'icore --help' to see the commands"}
		}
		code = writeErrorColor(stderr, err, app.machine(), app.colorOn(stderr))
	}
	if latest := notifier.Result(); latest != "" && !app.machine() {
		exe, _ := release.Executable()
		fmt.Fprintf(stderr, "\nA new release of icore is available: %s -> %s\nTo upgrade, run: %s\n",
			buildinfo.Version, latest, release.UpgradeHint(release.DetectInstallMethod(exe)))
	}
	return code
}

// updateCheckEnabled honours `icore config set update_check false`.
func updateCheckEnabled() bool {
	f, _, err := config.Load()
	return err != nil || f.UpdateCheck == nil || *f.UpdateCheck
}

// skipsNotice is true for commands where an upgrade notice makes no sense.
func skipsNotice(args []string) bool {
	for _, a := range args {
		switch a {
		case "upgrade", "uninstall", "__complete", "completion", "mcp", "schema":
			return true
		}
	}
	return false
}

func isUnknownCommand(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return false
	}
	return strings.HasPrefix(err.Error(), "unknown command")
}
