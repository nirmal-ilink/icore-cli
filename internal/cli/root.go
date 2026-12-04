// Package cli is the command layer: it parses flags, calls the core library and
// prints results. It holds no iCORE logic of its own.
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
}

// IsInteractive reports whether both stdin and stderr are terminals, so prompting is allowed.
func (a *App) IsInteractive() bool {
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
golden records.`,
		Example: `  icore version
  icore upgrade
  icore version --json`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       buildinfo.Version,
	}
	root.SetIn(app.Stdin)
	root.SetOut(app.Stdout)
	root.SetErr(app.Stderr)
	root.SetVersionTemplate("icore {{.Version}}\n")

	pf := root.PersistentFlags()
	pf.BoolVar(&app.JSON, "json", false, "print machine-readable JSON (also for errors)")
	pf.BoolVarP(&app.Yes, "yes", "y", false, "do not ask for confirmation")
	pf.BoolVar(&app.NoColor, "no-color", false, "disable colour (also honours NO_COLOR)")

	root.AddCommand(
		newVersionCmd(app),
		newUpgradeCmd(app),
		newUninstallCmd(app),
	)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &Error{Code: ExitUsage, Message: err.Error()}
	})
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	release.CleanupOld()
	app := &App{Stdin: stdin, Stdout: stdout, Stderr: stderr}
	root := NewRootCmd(app)
	root.SetArgs(args)

	var notifier *release.Notifier
	if isTerminal(stderr) && !skipsNotice(args) {
		if dir, err := paths.StateDir(); err == nil {
			notifier = release.StartNotifier(dir, buildinfo.Version, release.NewClient())
		}
	}

	err := root.ExecuteContext(ctx)
	code := ExitOK
	if err != nil {
		if isUnknownCommand(err) {
			err = &Error{Code: ExitUsage, Message: err.Error(), Hint: "run 'icore --help' to see the commands"}
		}
		code = writeError(stderr, err, app.JSON)
	}
	if latest := notifier.Result(); latest != "" && !app.JSON {
		exe, _ := release.Executable()
		fmt.Fprintf(stderr, "\nA new release of icore is available: %s -> %s\nTo upgrade, run: %s\n",
			buildinfo.Version, latest, release.UpgradeHint(release.DetectInstallMethod(exe)))
	}
	return code
}

// skipsNotice is true for commands where an upgrade notice makes no sense.
func skipsNotice(args []string) bool {
	for _, a := range args {
		switch a {
		case "upgrade", "uninstall", "__complete", "completion":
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
