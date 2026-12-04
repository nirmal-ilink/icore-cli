package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
)

// ---- pagination -------------------------------------------------------------

// listOpts are --limit, --page and --all.
type listOpts struct {
	limit int
	page  int
	all   bool
}

func (o *listOpts) register(cmd *cobra.Command, defLimit int) {
	cmd.Flags().IntVar(&o.limit, "limit", defLimit, "maximum number of items to return")
	cmd.Flags().IntVar(&o.page, "page", 1, "page number (pages are --limit items long)")
	cmd.Flags().BoolVar(&o.all, "all", false, "return every item (ignores --limit and --page)")
}

func (o *listOpts) validate() error {
	if o.limit < 1 {
		return Usagef("--limit must be at least 1")
	}
	if o.page < 1 {
		return Usagef("--page must be at least 1")
	}
	if o.all && o.page > 1 {
		return Usagef("--all and --page cannot be combined")
	}
	return nil
}

// fetch runs the right paging strategy for a list endpoint whose pages are at most maxPage long.
func fetchList[T any](ctx context.Context, o listOpts, maxPage int, f func(ctx context.Context, page, size int) (api.Page[T], error)) ([]T, int, error) {
	switch {
	case o.all:
		return api.Collect(ctx, maxPage, 1, 0, f)
	case o.page > 1:
		if o.limit > maxPage {
			return nil, 0, Usagef("with --page, --limit can be at most %d for this list", maxPage)
		}
		p, err := f(ctx, o.page, o.limit)
		return p.Items, p.Total, err
	default:
		return api.Collect(ctx, maxPage, 1, o.limit, f)
	}
}

// ---- output -------------------------------------------------------------------

// table prints rows aligned for a terminal, or tab-separated when piped.
func (a *App) table(w io.Writer, header []string, rows [][]string) {
	if !isTerminal(a.Stdout) {
		fmt.Fprintln(w, strings.Join(header, "\t"))
		for _, r := range rows {
			for i := range r {
				r[i] = strings.NewReplacer("\t", " ", "\n", " ").Replace(auth.Printable(r[i]))
			}
			fmt.Fprintln(w, strings.Join(r, "\t"))
		}
		return
	}
	for _, r := range rows {
		for i := range r {
			r[i] = truncate(strings.ReplaceAll(auth.Printable(r[i]), "\t", " "), 48)
		}
	}
	renderTable(w, header, rows, a.colorOn(a.Stdout))
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-3]) + "..."
}

// printList prints a list result: ids only with --quiet, else the chosen format.
func printList[T any](a *App, items []T, total int, id func(T) string, header []string, row func(T) []string) error {
	if items == nil {
		items = []T{}
	}
	if a.Quiet {
		for _, it := range items {
			fmt.Fprintln(a.Stdout, oneLine(id(it)))
		}
		return nil
	}
	err := a.print(items, func(w io.Writer) {
		rows := make([][]string, len(items))
		for i, it := range items {
			rows[i] = row(it)
		}
		a.table(w, header, rows)
	})
	if err == nil && !a.machine() && total > len(items) {
		a.hint("Showing %d of %d. Use --limit, --page or --all for more.", len(items), total)
	}
	return err
}

// hint prints a next-step suggestion to stderr for people (never for machines or --quiet).
func (a *App) hint(format string, args ...any) {
	if a.machine() || a.Quiet || !isTerminal(a.Stderr) {
		return
	}
	fmt.Fprintln(a.Stderr, oneLine(fmt.Sprintf(format, args...)))
}

// oneLine makes server text safe for a terminal line: no control characters, no newlines.
func oneLine(s string) string {
	return strings.ReplaceAll(auth.Printable(s), "\n", " ")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func fmtFloat(p *float64, prec int) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%.*f", prec, *p)
}

func fmtInt(p *int64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%d", *p)
}

func fmtDur(p *float64) string {
	if p == nil {
		return "-"
	}
	return (time.Duration(*p) * time.Second).Round(time.Second).String()
}

// shortTime turns an ISO timestamp into "2006-01-02 15:04" in local time for tables.
func shortTime(s string) string {
	if s == "" {
		return "-"
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04")
}

// ---- input --------------------------------------------------------------------

// readSpec decodes a JSON or YAML file ("-" = stdin) into v, rejecting unknown fields.
func (a *App) readSpec(path string, v any) error {
	var r io.Reader
	switch path {
	case "":
		return Usagef("a spec file is required: -f FILE (or -f - for stdin)")
	case "-":
		r = a.Stdin
	default:
		f, err := os.Open(path) // #nosec G304 -- the user names the spec file
		if err != nil {
			return Usagef("%v", err)
		}
		defer f.Close()
		r = f
	}
	const maxSpec = 1 << 20
	data, err := io.ReadAll(io.LimitReader(r, maxSpec+1))
	if err != nil {
		return err
	}
	if len(data) > maxSpec {
		return Usagef("reading %s: larger than 1 MiB", path)
	}
	if strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(v); err != nil {
			return Usagef("reading %s: %v", path, err)
		}
		if dec.More() {
			return Usagef("reading %s: unexpected data after the JSON document", path)
		}
		return nil
	}
	// YAML, decoded straight into the typed spec with unknown keys refused. Quote
	// values that must stay text (for example "1.10" or "0123").
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return Usagef("reading %s: %v", path, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Usagef("reading %s: only one YAML document is allowed", path)
	}
	return nil
}

// ---- dry run --------------------------------------------------------------------

// dryRun is what --dry-run prints: the request icore would send, nothing sent.
type dryRun struct {
	DryRun bool   `json:"dry_run"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Body   any    `json:"body,omitempty"`
	Note   string `json:"note"`
}

func (a *App) printDryRun(method, path string, body any) error {
	path = escapePathSegments(path)
	d := dryRun{DryRun: true, Method: method, Path: path, Body: body,
		Note: "client-side dry run: the input was validated locally and nothing was sent to iCORE"}
	return a.print(d, func(w io.Writer) {
		fmt.Fprintf(w, "Dry run: would send %s %s\n", method, path)
		if body != nil {
			b, _ := json.MarshalIndent(body, "  ", "  ")
			fmt.Fprintf(w, "  %s\n", b)
		}
		fmt.Fprintln(w, "Nothing was sent.")
	})
}

// ---- waiting ----------------------------------------------------------------------

// spinner shows progress on stderr for people; silent for machines and pipes.
type spinner struct {
	a      *App
	mu     sync.Mutex
	msg    string
	stop   chan struct{}
	done   chan struct{}
	active bool
}

func (a *App) startSpinner(msg string) *spinner {
	s := &spinner{a: a, msg: oneLine(msg), stop: make(chan struct{}), done: make(chan struct{})}
	f, _ := a.Stderr.(*os.File)
	if a.machine() || a.Quiet || !isTerminal(a.Stderr) || os.Getenv("TERM") == "dumb" || f == nil || !enableVirtualTerminal(f) {
		close(s.done)
		return s
	}
	s.active = true
	go func() {
		defer close(s.done)
		frames := []string{"|", "/", "-", "\\"}
		t := time.NewTicker(150 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			select {
			case <-s.stop:
				fmt.Fprintf(a.Stderr, "\r\033[K")
				return
			case <-t.C:
				s.mu.Lock()
				msg := s.msg
				s.mu.Unlock()
				fmt.Fprintf(a.Stderr, "\r\033[K%s %s", frames[i%len(frames)], msg)
			}
		}
	}()
	return s
}

func (s *spinner) update(msg string) {
	s.mu.Lock()
	s.msg = oneLine(msg)
	s.mu.Unlock()
}

func (s *spinner) Stop() {
	if s.active {
		close(s.stop)
	}
	<-s.done
}

// interrupted turns a context cancellation into a clear message.
func interrupted(ctx context.Context, what string) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return &Error{Code: ExitInterrupted, Message: "interrupted; " + what}
	}
	return nil
}

// escapePathSegments escapes each segment of an API path the way the client does.
func escapePathSegments(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/")
}

// checkID rejects ids that would change which endpoint is called.
func checkID(name, id string) error {
	switch {
	case strings.TrimSpace(id) == "":
		return Usagef("%s is empty", name)
	case id == "." || id == ".." || strings.Contains(id, "/"):
		return Usagef("%s %q is not a valid id", name, id)
	case len(id) > 256:
		return Usagef("%s is too long", name)
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return Usagef("%s contains control characters", name)
		}
	}
	return nil
}

// runList prints a server-paged list. With --all, JSON Lines and -q output stream page
// by page (constant memory); other formats collect first because they print one document.
func runList[T any](a *App, ctx context.Context, o listOpts, maxPage int,
	fetch func(ctx context.Context, page, size int) (api.Page[T], error),
	id func(T) string, header []string, row func(T) []string) error {
	if o.all && (a.Quiet || a.outputFormat() == "jsonl") {
		enc := json.NewEncoder(a.Stdout)
		enc.SetEscapeHTML(false)
		var prevFirst, prevLast string
		_, err := api.EachPage(ctx, maxPage, fetch, func(items []T) error {
			first, last := id(items[0]), id(items[len(items)-1])
			if first == prevFirst && last == prevLast {
				return fmt.Errorf("the server returned the same page twice; stopped to avoid duplicates")
			}
			prevFirst, prevLast = first, last
			for _, it := range items {
				if a.Quiet {
					if _, err := fmt.Fprintln(a.Stdout, oneLine(id(it))); err != nil {
						return err
					}
					continue
				}
				if err := enc.Encode(it); err != nil {
					return err
				}
			}
			return nil
		})
		return err
	}
	items, total, err := fetchList(ctx, o, maxPage, fetch)
	if err != nil {
		return err
	}
	return printList(a, items, total, id, header, row)
}

// sliceList applies --limit/--page/--all to a list the server returns whole.
func sliceList[T any](items []T, o listOpts) ([]T, int) {
	total := len(items)
	if o.all {
		return items, total
	}
	start := (o.page - 1) * o.limit
	if start >= total {
		return []T{}, total
	}
	end := start + o.limit
	if end > total {
		end = total
	}
	return items[start:end], total
}
