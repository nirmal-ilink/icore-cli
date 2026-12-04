package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

func newRunCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "run",
		Aliases: []string{"runs", "pipeline"},
		Short:   "Start and follow pipeline runs",
		Long: `Start pipeline runs and follow them: ingestion, cleansing, profiling,
entity_resolution and survivorship run as a Databricks job; iCORE tracks each
run and its stages.`,
		Example: `  icore run start --connector 7ad82d6f-... --wait
  icore run list --status running
  icore run get 796b1ab4-2f95-48cb-ac00-493216a9600b
  icore run logs 796b1ab4-2f95-48cb-ac00-493216a9600b --follow`,
	}
	cmd.AddCommand(newRunStartCmd(app), newRunListCmd(app), newRunGetCmd(app), newRunWaitCmd(app), newRunLogsCmd(app), newRunCancelCmd(app))
	return cmd
}

func runRow(r api.Run) []string {
	target := r.EntityName
	if target == "" {
		target = r.ConnectorID
	}
	return []string{r.ID, r.Status, orDash(r.CurrentStage), target, r.Origin, shortTime(r.StartedAt), fmtDur(r.DurationSeconds)}
}

var runHeader = []string{"ID", "STATUS", "STAGE", "TARGET", "ORIGIN", "STARTED", "DURATION"}

func newRunListCmd(app *App) *cobra.Command {
	var lo listOpts
	var f api.RunFilter
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List pipeline runs, newest first",
		Example: `  icore run list
  icore run list --status failed --limit 50
  icore run list --entity 92237bcf-... --origin eval --json
  icore run list --all -o jsonl`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := lo.validate(); err != nil {
				return err
			}
			if f.Status != "" && !oneOf(f.Status, "active", "pending", "running", "succeeded", "failed", "cancelled") {
				return Usagef("--status must be one of active, pending, running, succeeded, failed, cancelled")
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			r, _, _, _ := app.Config()
			f.Domains = r.Profile.Domains
			return runList(app, cmd.Context(), lo, 100, func(ctx context.Context, page, size int) (api.Page[api.Run], error) {
				return a.RunsPage(ctx, f, page, size)
			}, func(r api.Run) string { return r.ID }, runHeader, runRow)
		},
	}
	lo.register(cmd, 25)
	cmd.Flags().StringVar(&f.Status, "status", "", "active, pending, running, succeeded, failed or cancelled")
	cmd.Flags().StringVar(&f.EntityID, "entity", "", "only runs of this master entity")
	cmd.Flags().BoolVar(&f.Mine, "mine", false, "only runs you started")
	cmd.Flags().StringVar(&f.Origin, "origin", "", "real, eval, demo or all")
	return cmd
}

func newRunGetCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "get <run-id>",
		Short: "Show a run and its stages",
		Example: `  icore run get 796b1ab4-2f95-48cb-ac00-493216a9600b
  icore run get 796b1ab4-2f95-48cb-ac00-493216a9600b --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("run id", args[0]); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			d, err := a.Run(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return app.print(d, func(w io.Writer) { printRunDetail(app, w, d) })
		},
	}
}

func printRunDetail(app *App, w io.Writer, d *api.RunDetail) {
	app.table(w, []string{"FIELD", "VALUE"}, [][]string{
		{"id", d.ID}, {"status", d.Status}, {"stage", orDash(d.CurrentStage)},
		{"stages requested", orDash(strings.Join(d.StagesRequested, ", "))},
		{"entity", orDash(strings.TrimSpace(d.EntityName + " " + d.EntityID))}, {"connector", orDash(d.ConnectorID)},
		{"origin", d.Origin}, {"triggered by", orDash(d.TriggeredBy)},
		{"started", shortTime(d.StartedAt)}, {"finished", shortTime(d.FinishedAt)}, {"duration", fmtDur(d.DurationSeconds)},
		{"records in / out", fmtInt(d.RecordsIn) + " / " + fmtInt(d.RecordsOut)},
	})
	if d.Error != "" {
		fmt.Fprintf(w, "\nError: %s\n", oneLine(d.Error))
	}
	if len(d.Stages) > 0 {
		fmt.Fprintln(w)
		rows := [][]string{}
		for _, s := range d.Stages {
			rows = append(rows, []string{s.Stage, s.Status, shortTime(s.StartedAt), fmtDur(s.DurationSeconds), fmtInt(s.RecordsIn), fmtInt(s.RecordsOut), orDash(s.Error)})
		}
		app.table(w, []string{"STAGE", "STATUS", "STARTED", "DURATION", "IN", "OUT", "ERROR"}, rows)
	}
}

func newRunStartCmd(app *App) *cobra.Command {
	var req api.StartRunRequest
	var wait, dryRun bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "start --connector <id>",
		Short: "Start a pipeline run",
		Long: `Start a pipeline run for a connector, or for a master entity across its
source mappings. Only one run per connector (or entity) can be active; starting
another exits 5 and names the active run.

With --wait, icore follows the run until it finishes and exits 0 only if it
succeeded; --json then prints the finished run, as icore run wait does (its
schema is run_wait.schema.json). Ctrl-C stops waiting; the run keeps going on
Databricks.

Not retried automatically (iCORE has no idempotency key). If the connection
drops, check with: icore run list --mine --status active
Requires the Admin or Developer role.`,
		Example: `  icore run start --connector 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
  icore run start --connector 7ad82d6f-... --entity 92237bcf-... --wait
  icore run start --connector 7ad82d6f-... --stages ingestion,cleansing --dry-run`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if req.ConnectorID == "" {
				return Usagef("--connector is required")
			}
			for _, s := range req.Stages {
				if !oneOf(s, api.Stages...) {
					return Usagef("unknown stage %q (stages: %s)", s, strings.Join(api.Stages, ", "))
				}
			}
			if len(req.SourceMappingIDs) > 0 && req.EntityID == "" {
				return Usagef("--source-mapping needs --entity")
			}
			if dryRun {
				return app.printDryRun(http.MethodPost, "/api/pipeline", req)
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			started, err := a.StartRun(cmd.Context(), req)
			if err != nil {
				var ce *client.Error
				if errors.As(err, &ce) && ce.Code == "RUN_ALREADY_ACTIVE" {
					e := fromClientError(ce)
					e.Hint = "follow it with: icore run wait <active run id>  (see: icore run list --status active)"
					return e
				}
				return err
			}
			if !wait {
				if err := app.print(started, func(w io.Writer) { fmt.Fprintf(w, "Started run %s\n", oneLine(started.RunID)) }); err != nil {
					return err
				}
				app.hint("Next: icore run wait %s", started.RunID)
				return nil
			}
			return app.waitRun(cmd.Context(), a, started.RunID, timeout)
		},
	}
	f := cmd.Flags()
	f.StringVar(&req.ConnectorID, "connector", "", "connector id (required)")
	f.StringVar(&req.EntityID, "entity", "", "run for this master entity")
	f.StringSliceVar(&req.SourceMappingIDs, "source-mapping", nil, "limit an entity run to these source mappings")
	f.StringSliceVar(&req.Stages, "stages", nil, "stages to run (default all): "+strings.Join(api.Stages, ","))
	f.StringVar(&req.RunName, "name", "", "a name for the run")
	f.BoolVar(&wait, "wait", false, "wait until the run finishes")
	f.DurationVar(&timeout, "timeout", 0, "with --wait, give up waiting after this long (e.g. 45m); 0 = no limit")
	f.BoolVar(&dryRun, "dry-run", false, "validate and show the request without sending it")
	return cmd
}

func newRunWaitCmd(app *App) *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "wait <run-id>",
		Short: "Wait for a run to finish",
		Long: `Follow a run until it succeeds, fails or is cancelled. Exits 0 if it
succeeded, 1 if it failed or was cancelled, 6 if --timeout passed first.
Ctrl-C stops waiting; the run keeps going.`,
		Example: `  icore run wait 796b1ab4-2f95-48cb-ac00-493216a9600b
  icore run wait 796b1ab4-... --timeout 30m --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("run id", args[0]); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			return app.waitRun(cmd.Context(), a, args[0], timeout)
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "give up waiting after this long (e.g. 45m); 0 = no limit")
	return cmd
}

// pollInterval between status checks; a variable so tests can shorten it.
var pollInterval = 10 * time.Second

// maxPollFailures is how many failed status checks in a row a long wait survives.
const maxPollFailures = 6

// transient reports whether an error may go away on its own (network, 5xx, 429).
func transient(err error) bool {
	var ce *client.Error
	return errors.As(err, &ce) && ce.Retryable()
}

func (app *App) waitRun(ctx context.Context, a *api.API, id string, timeout time.Duration) error {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	sp := app.startSpinner("Waiting for run " + id + "...")
	var d *api.RunDetail
	var err error
	failures := 0
	for {
		d, err = a.Run(ctx, id)
		if err != nil && transient(err) && failures < maxPollFailures && ctx.Err() == nil {
			failures++
			sp.update(fmt.Sprintf("Run %s: status check failed (%d of %d), retrying...", short(id), failures, maxPollFailures))
			select {
			case <-ctx.Done():
			case <-time.After(pollInterval):
			}
			continue
		}
		failures = 0
		if err != nil {
			sp.Stop()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return &Error{Code: ExitRetryable, Message: fmt.Sprintf("run %s still not finished after %s", id, timeout), Hint: "keep waiting with: icore run wait " + id, Retryable: true}
			}
			if ierr := interrupted(ctx, "the run keeps going; follow it with: icore run wait "+id); ierr != nil {
				return ierr
			}
			return err
		}
		if d.Terminal() {
			break
		}
		sp.update(fmt.Sprintf("Run %s: %s (%s)", short(id), d.Status, orDash(d.CurrentStage)))
		select {
		case <-ctx.Done():
			sp.Stop()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return &Error{Code: ExitRetryable, Message: fmt.Sprintf("run %s still %s after %s", id, d.Status, timeout), Hint: "keep waiting with: icore run wait " + id, Retryable: true}
			}
			return &Error{Code: ExitInterrupted, Message: "stopped waiting; the run keeps going. Follow it with: icore run wait " + id}
		case <-time.After(pollInterval):
		}
	}
	sp.Stop()
	if err := app.print(d, func(w io.Writer) { printRunDetail(app, w, d) }); err != nil {
		return err
	}
	if d.Status != "succeeded" {
		msg := fmt.Sprintf("run %s %s", id, d.Status)
		if d.Error != "" {
			msg += ": " + d.Error
		}
		return &Error{Code: ExitError, Message: msg, Hint: "see the logs: icore run logs " + id}
	}
	return nil
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func newRunLogsCmd(app *App) *cobra.Command {
	var f api.LogFilter
	var follow bool
	cmd := &cobra.Command{
		Use:   "logs <run-id>",
		Short: "Show a run's log lines",
		Long: `Show the newest log lines of a run (up to 500), oldest first. --follow keeps
printing new lines until the run finishes; with -o jsonl each line is one JSON
object, which suits streaming into other tools.`,
		Example: `  icore run logs 796b1ab4-2f95-48cb-ac00-493216a9600b
  icore run logs 796b1ab4-... --level ERROR
  icore run logs 796b1ab4-... --follow -o jsonl`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if f.Level != "" {
				f.Level = strings.ToUpper(f.Level)
				if !oneOf(f.Level, "INFO", "WARN", "ERROR") {
					return Usagef("--level must be INFO, WARN or ERROR")
				}
			}
			if f.Limit < 1 || f.Limit > 500 {
				return Usagef("--limit must be between 1 and 500")
			}
			if err := checkID("run id", args[0]); err != nil {
				return err
			}
			if f.Stage != "" && !oneOf(f.Stage, api.Stages...) {
				return Usagef("unknown stage %q (stages: %s)", f.Stage, strings.Join(api.Stages, ", "))
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			lines, _, err := a.RunLogs(ctx, args[0], f)
			if err != nil {
				return err
			}
			if !follow {
				return app.printLogs(lines)
			}
			if f := app.outputFormat(); f == "json" || f == "yaml" {
				return Usagef("--follow streams lines; use -o jsonl (one JSON object per line) or the table output")
			}
			f.Limit = 500 // widest window per poll, so fewer lines are missed between polls
			// Lines have no id: remember a bounded window of what was printed. Lines
			// identical in time, stage and message are shown once.
			seen := map[string]bool{}
			var order []string
			emit := func(ls []api.LogLine) error {
				var fresh []api.LogLine
				for _, l := range ls {
					k := l.RawTime() + "\x00" + l.Stage + "\x00" + l.Message
					if !seen[k] {
						seen[k] = true
						order = append(order, k)
						fresh = append(fresh, l)
					}
				}
				for len(order) > 20000 {
					delete(seen, order[0])
					order = order[1:]
				}
				return app.streamLogs(fresh)
			}
			failures := 0
			if err := emit(lines); err != nil {
				return err
			}
			for {
				d, err := a.Run(ctx, args[0])
				if err != nil {
					if ierr := interrupted(ctx, "stopped following"); ierr != nil {
						return nil // Ctrl-C ends --follow normally
					}
					if transient(err) && failures < maxPollFailures {
						failures++
						app.warn("status check failed (%d of %d): %s", failures, maxPollFailures, asError(err).Error())
						select {
						case <-ctx.Done():
							return nil
						case <-time.After(pollInterval):
						}
						continue
					}
					return err
				}
				failures = 0
				ls, _, err := a.RunLogs(ctx, args[0], f)
				if err != nil {
					app.warn("reading new log lines failed: %s", asError(err).Error())
				} else if err := emit(ls); err != nil {
					return err
				}
				if d.Terminal() {
					return nil
				}
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(pollInterval):
				}
			}
		},
	}
	cmd.Flags().StringVar(&f.Stage, "stage", "", "only this stage")
	cmd.Flags().StringVar(&f.Level, "level", "", "only INFO, WARN or ERROR")
	cmd.Flags().IntVar(&f.Limit, "limit", 200, "newest lines to show (max 500); with --follow each poll reads the newest 500")
	cmd.Flags().BoolVar(&follow, "follow", false, "keep printing new lines until the run finishes")
	return cmd
}

func (app *App) printLogs(lines []api.LogLine) error {
	if lines == nil {
		lines = []api.LogLine{}
	}
	return app.print(lines, func(w io.Writer) { writeLogLines(w, lines) })
}

// streamLogs prints lines as they arrive: one JSON object per line for machines.
func (app *App) streamLogs(lines []api.LogLine) error {
	if app.machine() {
		enc := json.NewEncoder(app.Stdout)
		enc.SetEscapeHTML(false)
		for _, l := range lines {
			if err := enc.Encode(l); err != nil {
				return err
			}
		}
		return nil
	}
	writeLogLines(app.Stdout, lines)
	return nil
}

func writeLogLines(w io.Writer, lines []api.LogLine) {
	for _, l := range lines {
		fmt.Fprintf(w, "%s  %-5s  %-17s  %s\n", shortTime(l.Time), oneLine(l.Level), oneLine(orDash(l.Stage)), oneLine(l.Message))
	}
}

func newRunCancelCmd(app *App) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "cancel <run-id>",
		Short: "Cancel a run",
		Long: `Cancel a running pipeline: iCORE stops the Databricks job and marks the run
cancelled. Cancelling a finished run changes nothing. Asks for confirmation in
a terminal; scripts must pass --yes. Requires the Admin or Developer role.`,
		Example: `  icore run cancel 796b1ab4-2f95-48cb-ac00-493216a9600b
  icore run cancel 796b1ab4-... --yes --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("run id", args[0]); err != nil {
				return err
			}
			if dryRun {
				return app.printDryRun(http.MethodPost, "/api/pipeline/"+args[0], map[string]string{"action": "cancel"})
			}
			if err := app.Confirm(fmt.Sprintf("Cancel run %s?", args[0])); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			res, err := a.CancelRun(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return app.print(res, func(w io.Writer) {
				if res.AlreadyFinished {
					fmt.Fprintf(w, "Run %s had already finished; nothing to cancel.\n", oneLine(res.RunID))
				} else {
					fmt.Fprintf(w, "Cancelled run %s\n", oneLine(res.RunID))
				}
			})
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the request without sending it")
	return cmd
}

func oneOf(v string, options ...string) bool {
	for _, o := range options {
		if v == o {
			return true
		}
	}
	return false
}

// warn prints a warning on stderr (sanitised), also in machine mode, never on stdout.
func (app *App) warn(format string, args ...any) {
	fmt.Fprintln(app.Stderr, "warning: "+oneLine(fmt.Sprintf(format, args...)))
}
