package cli

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
)

// float64Flag is an optional float flag (unset = nil).
type float64Flag struct {
	set bool
	v   float64
}

func (f *float64Flag) String() string {
	if !f.set {
		return ""
	}
	return strconv.FormatFloat(f.v, 'f', -1, 64)
}
func (f *float64Flag) Set(s string) error {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("%q is not a number", s)
	}
	f.v, f.set = v, true
	return nil
}
func (f *float64Flag) Type() string { return "float" }
func (f *float64Flag) ptr() *float64 {
	if !f.set {
		return nil
	}
	v := f.v
	return &v
}

func newMetricsCmd(app *App) *cobra.Command {
	var metrics []string
	cmd := &cobra.Command{
		Use:   "metrics",
		Short: "Show iCORE's dashboard metrics",
		Long: `Show the metrics on iCORE's dashboard, as iCORE computes them (real data
only; eval and demo rows are left out). Metrics: ` + strings.Join(api.Metrics, ", ") + `.`,
		Example: `  icore metrics
  icore metrics --metric kpi-gold --metric match-status --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(metrics) == 0 {
				metrics = []string{"kpi-records", "kpi-gold", "match-status", "origin-summary"}
			}
			for _, m := range metrics {
				if !oneOf(m, api.Metrics...) {
					return Usagef("unknown metric %q (metrics: %s)", m, strings.Join(api.Metrics, ", "))
				}
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			r, _, _, _ := app.Config()
			out := metricsResult{}
			for _, m := range metrics {
				rows, err := a.Metric(cmd.Context(), m, r.Profile.Domains)
				if err != nil {
					return err
				}
				out[m] = rows
			}
			return app.print(out, func(w io.Writer) {
				for i, m := range metrics {
					if i > 0 {
						fmt.Fprintln(w)
					}
					fmt.Fprintf(w, "%s\n", m)
					rows := out[m]
					if len(rows) == 0 {
						fmt.Fprintln(w, "  (no data)")
						continue
					}
					cols := make([]string, 0, len(rows[0]))
					for k := range rows[0] {
						cols = append(cols, k)
					}
					sort.Strings(cols)
					tr := make([][]string, len(rows))
					for j, row := range rows {
						for _, c := range cols {
							tr[j] = append(tr[j], fmt.Sprint(nilDash(row[c])))
						}
					}
					header := make([]string, len(cols))
					for j, c := range cols {
						header[j] = strings.ToUpper(c)
					}
					app.table(w, header, tr)
				}
			})
		},
	}
	cmd.Flags().StringSliceVar(&metrics, "metric", nil, "metric to show (repeatable; default: kpi-records, kpi-gold, match-status, origin-summary)")
	return cmd
}

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func auditFilterFlags(cmd *cobra.Command, f *api.AuditFilter) {
	cmd.Flags().StringVar(&f.Since, "since", "", "from this date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&f.Until, "until", "", "up to this date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&f.Module, "module", "", "auth, dashboard, connectors, pipeline, match-review, users, steward or system")
	cmd.Flags().StringVar(&f.User, "user", "", "events by users whose email contains this text")
	cmd.Flags().StringVar(&f.Status, "status", "", "success, failure or warning")
}

func validateAudit(f api.AuditFilter) error {
	for _, d := range []string{f.Since, f.Until} {
		if d != "" && !isoDate.MatchString(d) {
			return Usagef("dates must be YYYY-MM-DD, got %q", d)
		}
	}
	if f.Module != "" && !oneOf(f.Module, "auth", "dashboard", "connectors", "pipeline", "match-review", "users", "steward", "system") {
		return Usagef("unknown --module %q", f.Module)
	}
	if f.Status != "" && !oneOf(f.Status, "success", "failure", "warning") {
		return Usagef("--status must be success, failure or warning")
	}
	return nil
}

func newAuditCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Read the audit log",
		Example: `  icore audit list --since 2026-12-01 --module pipeline
  icore audit export --since 2026-11-01 --file audit.csv`,
	}
	cmd.AddCommand(newAuditListCmd(app), newAuditExportCmd(app))
	return cmd
}

func newAuditListCmd(app *App) *cobra.Command {
	var lo listOpts
	var f api.AuditFilter
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List audit events, newest first",
		Example: `  icore audit list
  icore audit list --since 2026-12-01 --user alice --module users --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := lo.validate(); err != nil {
				return err
			}
			if err := validateAudit(f); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			return runList(app, cmd.Context(), lo, 200, func(ctx context.Context, page, size int) (api.Page[api.AuditEvent], error) {
				return a.AuditPage(ctx, f, page, size)
			}, func(e api.AuditEvent) string { return e.ID },
				[]string{"TIME", "USER", "MODULE", "ACTION", "STATUS", "TARGET"},
				func(e api.AuditEvent) []string {
					return []string{shortTime(e.Time), e.User, e.Module, e.Action, e.Status, strings.TrimSpace(e.TargetType + " " + e.TargetID)}
				})
		},
	}
	lo.register(cmd, 25)
	auditFilterFlags(cmd, &f)
	return cmd
}

func newAuditExportCmd(app *App) *cobra.Command {
	var f api.AuditFilter
	var file string
	var force bool
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export the audit log as CSV",
		Long:  "Export audit events as CSV (iCORE's export, up to 50,000 rows) to a file, or to stdout with --file -. An existing file is not overwritten unless you pass --force.",
		Example: `  icore audit export --since 2026-11-01 --file audit.csv
  icore audit export --module users --file - | head`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateAudit(f); err != nil {
				return err
			}
			if file == "" {
				return Usagef("--file is required (use --file - for stdout)")
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			data, err := a.AuditCSV(cmd.Context(), f)
			if err != nil {
				return err
			}
			if data, err = neutraliseCSV(data); err != nil {
				return &Error{Code: ExitError, Message: "iCORE returned CSV that does not parse: " + err.Error()}
			}
			if file == "-" {
				_, err := app.Stdout.Write(data)
				return err
			}
			rows, err := csvRows(data)
			if err != nil {
				return &Error{Code: ExitError, Message: "iCORE returned CSV that does not parse: " + err.Error()}
			}
			if err := writeFileAtomic(file, data, force); err != nil {
				return err
			}
			return app.print(auditExport{File: file, Rows: rows, Bytes: len(data)}, func(w io.Writer) {
				fmt.Fprintf(w, "Wrote %d event(s) to %s\n", rows, file)
			})
		},
	}
	auditFilterFlags(cmd, &f)
	cmd.Flags().StringVar(&file, "file", "", "where to write the CSV (- for stdout)")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite the file if it exists")
	return cmd
}

func newDomainCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "domain",
		Aliases: []string{"domains"},
		Short:   "List business domains",
		Example: "  icore domain list",
	}
	cmd.AddCommand(&cobra.Command{
		Use:     "list",
		Short:   "List domains with their entity and connector counts",
		Long:    "List the business domains that hold master entities or connectors (eval data left out). Use one as --domain or `icore config set domains`.",
		Example: "  icore domain list\n  icore domain list -q",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			ds, err := a.Domains(cmd.Context())
			if err != nil {
				return err
			}
			return printList(app, ds, len(ds), func(d api.Domain) string { return d.Domain },
				[]string{"DOMAIN", "ENTITIES", "CONNECTORS"},
				func(d api.Domain) []string {
					return []string{d.Domain, fmt.Sprint(d.Entities), fmt.Sprint(d.Connectors)}
				})
		},
	})
	return cmd
}

var _ = context.Background

// csvRows counts data rows (quoted newlines included correctly), excluding the header.
func csvRows(data []byte) (int, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	n := 0
	for {
		_, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err
		}
		n++
	}
	if n > 0 {
		n-- // header
	}
	return n, nil
}

// writeFileAtomic writes via a temp file in the same folder and a rename, owner-only,
// and refuses to replace an existing file (or a link) unless force is set.
func writeFileAtomic(path string, data []byte, force bool) error {
	return writeFileAtomicMode(path, data, 0o600, force)
}

// writeFileAtomicMode is writeFileAtomic with the file's permissions given.
func writeFileAtomicMode(path string, data []byte, mode os.FileMode, force bool) error {
	if st, err := os.Lstat(path); err == nil {
		if !force {
			return Usagef("%s already exists; pass --force to overwrite it", path)
		}
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return Usagef("%s is not a regular file; refusing to overwrite it", path)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".icore-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// neutraliseCSV prefixes cells that a spreadsheet would run as a formula (they start
// with =, +, -, @, tab or carriage return) with a single quote. Audit events carry
// text other people typed (names, notes), so the export must not run it.
func neutraliseCSV(data []byte) ([]byte, error) {
	bom := []byte{0xef, 0xbb, 0xbf}
	hadBOM := bytes.HasPrefix(data, bom)
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, bom)))
	r.FieldsPerRecord = -1
	var buf bytes.Buffer
	if hadBOM {
		buf.Write(bom)
	}
	w := csv.NewWriter(&buf)
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		for i, c := range rec {
			if c != "" && strings.ContainsRune("=+-@\t\r", rune(c[0])) {
				rec[i] = "'" + c
			}
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}
