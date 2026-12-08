package shell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Options configure a session.
type Options struct {
	Host        Host
	Profile     string   // the profile the session starts with ("" for the default)
	Executable  string   // the icore binary each command runs as
	Env         []string // the child's environment
	HistoryPath string   // "" keeps no history
	Stdin       io.Reader
	Stdout      io.Writer
	Color       bool
	Width       int
}

// exitNames are icore's documented exit codes (icore help exit-codes).
var exitNames = map[int]string{
	1: "error", 2: "usage", 3: "sign-in or permission", 4: "not found",
	5: "conflict", 6: "try again", 7: "network", 130: "interrupted",
}

// Run starts the session and returns when you leave it.
func Run(ctx context.Context, o Options) error {
	if o.Host == nil || o.Executable == "" {
		return errors.New("shell: Host and Executable are required")
	}
	// Ctrl-C while a command runs reaches this process too: keep the session alive and
	// let the command decide what to do with it. (Bubble Tea reads Ctrl-C at the prompt
	// as a key, so this only matters while a command has the terminal.)
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	go func() {
		for range sig {
		}
	}()

	fmt.Fprint(o.Stdout, o.Host.Header(o.Width, o.Color))
	p := tea.NewProgram(newModel(o),
		tea.WithContext(ctx),
		tea.WithInput(o.Stdin),
		tea.WithOutput(o.Stdout),
	)
	_, err := p.Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}

// childRun runs one icore command with the terminal: the echo line, the command, and
// a footer with how it ended. Bubble Tea hands over the terminal for the duration
// (tea.Exec), so the command sees a real terminal exactly as it would on its own.
type childRun struct {
	exe   string
	env   []string
	plan  plan
	echo  string
	names map[int]string
	st    styles

	stdin          io.Reader
	stdout, stderr io.Writer
	code           int
}

func (c *childRun) SetStdin(r io.Reader)  { c.stdin = r }
func (c *childRun) SetStdout(w io.Writer) { c.stdout = w }
func (c *childRun) SetStderr(w io.Writer) { c.stderr = w }

func (c *childRun) Run() error {
	fmt.Fprintln(c.stdout, c.echo)
	cmd := exec.Command(c.exe, c.plan.Args...) // #nosec G204 -- icore itself, arguments passed directly (no shell)
	cmd.Env = c.env
	cmd.Stdout, cmd.Stderr = c.stdout, c.stderr
	// The child inherits the terminal itself. Anything else would make Go copy input to
	// the child in the background, racing the prompt for keystrokes, so it gets none.
	if f, ok := c.stdin.(*os.File); ok {
		cmd.Stdin = f
	}
	start := time.Now()
	err := cmd.Run()
	took := time.Since(start)
	var exit *exec.ExitError
	switch {
	case err == nil:
		c.code = 0
	case errors.As(err, &exit):
		c.code = exit.ExitCode()
		if c.code < 0 { // killed by a signal (Ctrl-C on Unix)
			c.code = 130
		}
	default:
		c.code = 1
		fmt.Fprintln(c.stderr, "  could not start icore: "+err.Error())
	}
	fmt.Fprintln(c.stdout, c.st.footer(c.code, took, c.names))
	fmt.Fprintln(c.stdout)
	return nil
}
