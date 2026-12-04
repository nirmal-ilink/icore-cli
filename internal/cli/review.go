package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
)

// pairFilterFlags registers the shared pair filters.
func pairFilterFlags(cmd *cobra.Command, f *api.PairFilter, withSort bool) (minC, maxC *float64Flag) {
	fl := cmd.Flags()
	fl.StringVar(&f.RunID, "run", "", "pairs of this pipeline run (default: iCORE's current scope)")
	fl.StringVar(&f.EntityID, "entity", "", "pairs of this master entity")
	fl.StringVar(&f.ConnectorID, "connector", "", "pairs from this connector")
	fl.StringVar(&f.Category, "category", "", "possible, auto, no_match or all")
	fl.StringVar(&f.ReviewStatus, "status", "", "pending, or a decision: "+strings.Join(api.Decisions, ", "))
	fl.StringVar(&f.Search, "search", "", "text search on record names")
	fl.StringVar(&f.Origin, "origin", "", "real, eval, demo or all")
	fl.StringVar(&f.Sample, "sample", "", "spot_check or audit draws only")
	minC, maxC = &float64Flag{}, &float64Flag{}
	fl.Var(minC, "min-confidence", "lowest confidence (0-1)")
	fl.Var(maxC, "max-confidence", "highest confidence (0-1)")
	if withSort {
		fl.StringVar(&f.SortBy, "sort", "", "sort field (e.g. confidence, matchedAt)")
		fl.StringVar(&f.SortDir, "order", "", "asc or desc")
	}
	return
}

func finishPairFilter(app *App, f *api.PairFilter, minC, maxC *float64Flag) error {
	if f.Category != "" && !oneOf(f.Category, api.Categories...) {
		return Usagef("--category must be one of %s", strings.Join(api.Categories, ", "))
	}
	if f.ReviewStatus != "" && f.ReviewStatus != "pending" && !oneOf(f.ReviewStatus, api.Decisions...) {
		return Usagef("--status must be pending or one of %s", strings.Join(api.Decisions, ", "))
	}
	if f.Origin != "" && !oneOf(f.Origin, "real", "eval", "demo", "all") {
		return Usagef("--origin must be real, eval, demo or all")
	}
	if f.Sample != "" && !oneOf(f.Sample, "spot_check", "audit") {
		return Usagef("--sample must be spot_check or audit")
	}
	if f.SortDir != "" && !oneOf(f.SortDir, "asc", "desc") {
		return Usagef("--order must be asc or desc")
	}
	for _, r := range f.SortBy {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_') {
			return Usagef("--sort must be a field name")
		}
	}
	for _, id := range []string{f.RunID, f.EntityID, f.ConnectorID} {
		if id != "" {
			if err := checkID("id", id); err != nil {
				return err
			}
		}
	}
	f.ConfidenceMin, f.ConfidenceMax = minC.ptr(), maxC.ptr()
	for _, p := range []*float64{f.ConfidenceMin, f.ConfidenceMax} {
		if p != nil && (*p < 0 || *p > 1) {
			return Usagef("confidence must be between 0 and 1")
		}
	}
	r, _, _, _ := app.Config()
	f.Domains = r.Profile.Domains
	return nil
}

func newPairCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "pair",
		Aliases: []string{"pairs", "match"},
		Short:   "Review match pairs",
		Long: `Match pairs are two source records iCORE thinks may be the same real-world
entity. A pair id is "<record-a>::<record-b>".`,
		Example: `  icore pair list --category possible --run 5d5f7bef-...
  icore pair get CRM-0061::CRM-0062 --run 5d5f7bef-...
  icore pair resolve CRM-0061::CRM-0062 --decision confirmed --run 5d5f7bef-...`,
	}
	cmd.AddCommand(newPairListCmd(app), newPairGetCmd(app), newPairVerdictCmd(app), newPairResolveCmd(app), newPairUndoCmd(app))
	return cmd
}

func newPairListCmd(app *App) *cobra.Command {
	var lo listOpts
	var f api.PairFilter
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List match pairs",
		Example: `  icore pair list --category possible --limit 50
  icore pair list --run 5d5f7bef-... --status pending --min-confidence 0.7
  icore pair list --origin eval --all -o jsonl`,
		Args: cobra.NoArgs,
		RunE: nil,
	}
	minC, maxC := pairFilterFlags(cmd, &f, true)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := lo.validate(); err != nil {
			return err
		}
		if err := finishPairFilter(app, &f, minC, maxC); err != nil {
			return err
		}
		a, _, err := app.API(cmd.Context())
		if err != nil {
			return err
		}
		pairs, total, err := fetchList(cmd.Context(), lo, 200, func(ctx context.Context, page, size int) (api.Page[api.Pair], error) {
			return a.PairsPage(ctx, f, page, size)
		})
		if err != nil {
			return err
		}
		return printList(app, pairs, total, func(p api.Pair) string { return p.ID },
			[]string{"PAIR", "NAME A", "NAME B", "CONFIDENCE", "DECISION", "RUN"},
			func(p api.Pair) []string {
				dec := p.StewardDecision
				if dec == "" {
					dec = "pending"
				}
				return []string{p.ID, p.NameA, p.NameB, fmtFloat(p.Confidence, 3), dec, short(p.RunID)}
			})
	}
	lo.register(cmd, 25)
	return cmd
}

func newPairGetCmd(app *App) *cobra.Command {
	var run string
	cmd := &cobra.Command{
		Use:     "get <pair-id>",
		Short:   "Show a pair: both records side by side and its decision history",
		Example: "  icore pair get CRM-0061::CRM-0062 --run 5d5f7bef-...\n  icore pair get CRM-0061::CRM-0062 --run 5d5f7bef-... --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkID("pair id", args[0]); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			d, err := a.GetPair(cmd.Context(), args[0], run)
			if err != nil {
				return err
			}
			return app.print(d, func(w io.Writer) {
				dec := d.StewardDecision
				if dec == "" {
					dec = "pending"
				}
				fmt.Fprintf(w, "Pair %s  confidence %s  decision %s  run %s\n\n", oneLine(d.ID), fmtFloat(d.Confidence, 3), oneLine(dec), oneLine(orDash(d.RunID)))
				var ra, rb map[string]any
				_ = json.Unmarshal(d.RecordA, &ra)
				_ = json.Unmarshal(d.RecordB, &rb)
				keys := map[string]bool{}
				for k := range ra {
					keys[k] = true
				}
				for k := range rb {
					keys[k] = true
				}
				names := make([]string, 0, len(keys))
				for k := range keys {
					names = append(names, k)
				}
				sort.Strings(names)
				rows := [][]string{}
				for _, k := range names {
					va, vb := fmt.Sprint(nilDash(ra[k])), fmt.Sprint(nilDash(rb[k]))
					same := ""
					if va != vb {
						same = "*"
					}
					rows = append(rows, []string{k, va, vb, same})
				}
				app.table(w, []string{"ATTRIBUTE", "RECORD A", "RECORD B", "DIFF"}, rows)
			})
		},
	}
	cmd.Flags().StringVar(&run, "run", "", "the run whose queue holds the pair")
	return cmd
}

func nilDash(v any) any {
	if v == nil || v == "" {
		return "-"
	}
	return v
}

func newPairVerdictCmd(app *App) *cobra.Command {
	var run string
	cmd := &cobra.Command{
		Use:     "verdict <pair-id>",
		Short:   "Show the AI verdict stored for a pair",
		Long:    "Show the AI verdict iCORE recorded for a pair (it does not call a model).",
		Example: "  icore pair verdict CRM-0061::CRM-0062 --run 5d5f7bef-...\n  icore pair verdict CRM-0061::CRM-0062 --run 5d5f7bef-... --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, _, err := api.SplitPairID(args[0]); err != nil {
				return Usagef("%v", err)
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			v, err := a.PairVerdict(cmd.Context(), args[0], run)
			if err != nil {
				return err
			}
			return app.print(v, func(w io.Writer) {
				if v.Decision == "" {
					fmt.Fprintf(w, "No AI verdict (%s) %s\n", oneLine(v.Status), oneLine(v.NotJudgedReason))
					return
				}
				app.table(w, []string{"FIELD", "VALUE"}, [][]string{
					{"decision", v.Decision}, {"confidence", fmtFloat(v.Confidence, 3)}, {"reason code", orDash(v.ReasonCode)},
					{"reason", orDash(v.Reason)}, {"model", orDash(v.Model)}, {"judged", shortTime(v.JudgedAt)}, {"status", v.Status},
				})
			})
		},
	}
	cmd.Flags().StringVar(&run, "run", "", "the run whose queue holds the pair")
	return cmd
}

func newPairResolveCmd(app *App) *cobra.Command {
	var req api.ResolveRequest
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "resolve <pair-id> --decision <decision>",
		Short: "Record a steward decision on a pair",
		Long: `Record a decision on a pair: confirmed, rejected, merged, split, deferred or
skipped. iCORE keeps every decision (append-only); the latest one counts. Undo
your own latest decision with icore pair undo. rejected, merged and split can
change which records share a master, so they ask for confirmation (--yes in
scripts). Requires the Admin or Steward role.

Not retried automatically: each call appends a decision.`,
		Example: `  icore pair resolve CRM-0061::CRM-0062 --decision confirmed --run 5d5f7bef-...
  icore pair resolve CRM-0061::CRM-0062 --decision rejected --notes "different NPI" --dry-run`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, _, err := api.SplitPairID(args[0]); err != nil {
				return Usagef("%v", err)
			}
			if !oneOf(req.Decision, api.Decisions...) {
				return Usagef("--decision must be one of %s", strings.Join(api.Decisions, ", "))
			}
			if len(req.Notes) > 2000 {
				return Usagef("--notes is limited to 2000 characters")
			}
			if dryRun {
				return app.printDryRun(http.MethodPost, "/api/match-review/"+args[0]+"/resolve", req)
			}
			if oneOf(req.Decision, "rejected", "merged", "split") {
				if err := app.Confirm(fmt.Sprintf("Record %q on %s? A %s decision can change which records share a master.", req.Decision, args[0], req.Decision)); err != nil {
					return err
				}
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			d, err := a.ResolvePair(cmd.Context(), args[0], req)
			if err != nil {
				return err
			}
			if err := app.print(d, func(w io.Writer) {
				fmt.Fprintf(w, "Recorded %q on %s (decision %s)\n", oneLine(d.Decision), oneLine(d.PairID), oneLine(d.DecisionID))
			}); err != nil {
				return err
			}
			app.hint("Undo with: icore pair undo %s --decision-id %s --run %s", d.PairID, d.DecisionID, d.RunID)
			return nil
		},
	}
	cmd.Flags().StringVar(&req.Decision, "decision", "", strings.Join(api.Decisions, ", ")+" (required)")
	cmd.Flags().StringVar(&req.Notes, "notes", "", "why (kept with the decision)")
	cmd.Flags().StringVar(&req.RunID, "run", "", "the run whose queue holds the pair")
	cmd.Flags().StringVar(&req.QueueItemID, "queue-item", "", "the queue item id (from pair list --json)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "validate and show the request without sending it")
	return cmd
}

func newPairUndoCmd(app *App) *cobra.Command {
	var decisionID, run, queueItem string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "undo <pair-id> --decision-id <id>",
		Short: "Undo your latest decision on a pair",
		Long: `Undo your own latest decision on a pair. iCORE appends a row that restores the
previous decision; nothing is deleted. Exits 5 when the decision is no longer
the latest. Requires the Admin or Steward role.`,
		Example: "  icore pair undo CRM-0061::CRM-0062 --decision-id 4be1... --run 5d5f7bef-...\n  icore pair undo CRM-0061::CRM-0062 --decision-id 4be1... --run 5d5f7bef-... --dry-run",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, _, err := api.SplitPairID(args[0]); err != nil {
				return Usagef("%v", err)
			}
			if decisionID == "" {
				return Usagef("--decision-id is required (printed by icore pair resolve)")
			}
			if dryRun {
				return app.printDryRun(http.MethodPost, "/api/match-review/"+args[0]+"/undo",
					map[string]string{"decisionId": decisionID, "runId": run, "queueItemId": queueItem})
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			d, err := a.UndoDecision(cmd.Context(), args[0], decisionID, run, queueItem)
			if err != nil {
				return err
			}
			return app.print(d, func(w io.Writer) {
				fmt.Fprintf(w, "Undid %q on %s; now %s\n", oneLine(d.Decision), oneLine(d.PairID), oneLine(orDash(d.RestoredDecision)))
			})
		},
	}
	cmd.Flags().StringVar(&decisionID, "decision-id", "", "the decision to undo (required)")
	cmd.Flags().StringVar(&run, "run", "", "the run whose queue holds the pair")
	cmd.Flags().StringVar(&queueItem, "queue-item", "", "the queue item id")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the request without sending it")
	return cmd
}

func newReviewCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "review",
		Short: "Review queue statistics and bulk decisions",
		Example: `  icore review stats --run 5d5f7bef-...
  icore review bulk --run 5d5f7bef-... --category possible --max-confidence 0.75 --decision rejected --dry-run`,
	}
	cmd.AddCommand(newReviewStatsCmd(app), newReviewBulkCmd(app), newReviewBulkUndoCmd(app))
	return cmd
}

func newReviewStatsCmd(app *App) *cobra.Command {
	var f api.PairFilter
	cmd := &cobra.Command{
		Use:     "stats",
		Short:   "Count pairs in the review queue by category and decision",
		Example: "  icore review stats\n  icore review stats --run 5d5f7bef-... --json",
		Args:    cobra.NoArgs,
	}
	minC, maxC := pairFilterFlags(cmd, &f, false)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := finishPairFilter(app, &f, minC, maxC); err != nil {
			return err
		}
		a, _, err := app.API(cmd.Context())
		if err != nil {
			return err
		}
		s, err := a.ReviewStats(cmd.Context(), f)
		if err != nil {
			return err
		}
		return app.print(s, func(w io.Writer) {
			fmt.Fprintf(w, "%d pairs, %d reviewed\n\n", s.TotalPairs, s.ReviewedPairs)
			app.table(w, []string{"CATEGORY", "PAIRS"}, mapRows(s.ByCategory))
			fmt.Fprintln(w)
			app.table(w, []string{"DECISION", "PAIRS"}, mapRows(s.ByDecision))
		})
	}
	return cmd
}

func mapRows(m map[string]int64) [][]string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rows := make([][]string, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, []string{k, fmt.Sprint(m[k])})
	}
	return rows
}

type bulkOutcome struct {
	DryRun   bool             `json:"dry_run"`
	Decision string           `json:"decision"`
	Preview  *api.BulkPreview `json:"preview"`
	Result   *api.BulkResult  `json:"result,omitempty"`
}

func newReviewBulkCmd(app *App) *cobra.Command {
	var f api.PairFilter
	var decision, notes string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "bulk --decision <decision> <filters>",
		Short: "Apply one decision to every pair matching filters",
		Long: `Apply one decision to every pair that matches the filters (at most 10,000).
icore first asks iCORE for a preview (a real server-side dry run), shows the
count, asks for confirmation, then applies it only if the count is unchanged.
--dry-run stops after the preview. A scope is required: --run, --entity,
--connector or --queue-items. Undo with icore review bulk-undo <request-id>.
Requires the Admin or Steward role.`,
		Example: `  icore review bulk --run 5d5f7bef-... --category possible --max-confidence 0.6 --decision rejected --dry-run
  icore review bulk --run 5d5f7bef-... --category auto --decision confirmed --yes --json`,
		Args: cobra.NoArgs,
	}
	minC, maxC := pairFilterFlags(cmd, &f, false)
	cmd.Flags().StringSliceVar(&f.QueueItemIDs, "queue-items", nil, "these queue items only (at most 1000)")
	cmd.Flags().StringVar(&decision, "decision", "", strings.Join(api.Decisions, ", ")+" (required)")
	cmd.Flags().StringVar(&notes, "notes", "", "why (kept with each decision)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview the count on the server; write nothing")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := finishPairFilter(app, &f, minC, maxC); err != nil {
			return err
		}
		if !oneOf(decision, api.Decisions...) {
			return Usagef("--decision must be one of %s", strings.Join(api.Decisions, ", "))
		}
		if f.RunID == "" && f.EntityID == "" && f.ConnectorID == "" && len(f.QueueItemIDs) == 0 {
			return Usagef("a scope is required: --run, --entity, --connector or --queue-items")
		}
		if len(f.QueueItemIDs) > 1000 {
			return Usagef("--queue-items is limited to 1000 ids")
		}
		if !dryRun && len(f.QueueItemIDs) == 0 && f.Category == "" && f.ReviewStatus == "" {
			return Usagef("say which pairs: --category (possible, auto, no_match, all) and/or --status (e.g. pending), or --queue-items")
		}
		switch len(f.Domains) {
		case 0:
		case 1:
			f.Domain = f.Domains[0]
		default:
			return Usagef("a bulk decision takes one domain; pass a single --domain")
		}
		a, _, err := app.API(cmd.Context())
		if err != nil {
			return err
		}
		p, err := a.BulkPreview(cmd.Context(), f)
		if err != nil {
			return err
		}
		out := bulkOutcome{DryRun: dryRun, Decision: decision, Preview: p}
		if dryRun || p.Matched == 0 {
			return app.print(out, func(w io.Writer) {
				fmt.Fprintf(w, "%d pair(s) match (%d already decided). Nothing was written.\n", p.Matched, p.AlreadyDecided)
			})
		}
		if p.MaxItems > 0 && p.Matched > p.MaxItems {
			return Usagef("%d pairs match; a bulk decision is limited to %d. Narrow the filters", p.Matched, p.MaxItems)
		}
		if !app.machine() {
			fmt.Fprintf(app.Stderr, "Scope: %s\n", describeFilter(f))
			if p.AlreadyDecided > 0 {
				fmt.Fprintf(app.Stderr, "%d of them already have a decision, which this replaces (use --status pending to leave them alone).\n", p.AlreadyDecided)
			}
		}
		if err := app.Confirm(fmt.Sprintf("Record %q on %d pair(s) (%d already decided)?", decision, p.Matched, p.AlreadyDecided)); err != nil {
			return err
		}
		res, err := a.BulkApply(cmd.Context(), f, decision, notes, p.Matched)
		if err != nil {
			return err
		}
		out.Result = res
		if err := app.print(out, func(w io.Writer) {
			fmt.Fprintf(w, "Recorded %q on %d pair(s). Request id %s\n", oneLine(res.Decision), res.Written, oneLine(res.RequestID))
		}); err != nil {
			return err
		}
		app.hint("Undo with: icore review bulk-undo %s %s", res.RequestID, scopeFlags(f))
		return nil
	}
	return cmd
}

func scopeFlags(f api.PairFilter) string {
	var parts []string
	if f.RunID != "" {
		parts = append(parts, "--run "+f.RunID)
	}
	if f.EntityID != "" {
		parts = append(parts, "--entity "+f.EntityID)
	}
	if f.ConnectorID != "" {
		parts = append(parts, "--connector "+f.ConnectorID)
	}
	if len(f.QueueItemIDs) > 0 {
		parts = append(parts, "--queue-items "+strings.Join(f.QueueItemIDs, ","))
	}
	return strings.Join(parts, " ")
}

func newReviewBulkUndoCmd(app *App) *cobra.Command {
	var f api.PairFilter
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "bulk-undo <request-id> <scope>",
		Short: "Undo a bulk decision",
		Long: `Undo the decisions written by one bulk apply that are still the latest. Pass the
same scope the apply used (--run, --entity, --connector or --queue-items).
Requires the Admin or Steward role.`,
		Example: "  icore review bulk-undo 0380aff0-... --run 5d5f7bef-...\n  icore review bulk-undo 0380aff0-... --queue-items q1,q2 --yes --json",
		Args:    cobra.ExactArgs(1),
	}
	cmd.Flags().StringVar(&f.RunID, "run", "", "the run the apply was scoped to")
	cmd.Flags().StringVar(&f.EntityID, "entity", "", "the entity the apply was scoped to")
	cmd.Flags().StringVar(&f.ConnectorID, "connector", "", "the connector the apply was scoped to")
	cmd.Flags().StringSliceVar(&f.QueueItemIDs, "queue-items", nil, "the queue items the apply was scoped to")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the request without sending it")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if f.RunID == "" && f.EntityID == "" && f.ConnectorID == "" && len(f.QueueItemIDs) == 0 {
			return Usagef("pass the scope the apply used: --run, --entity, --connector or --queue-items")
		}
		if err := checkID("request id", args[0]); err != nil {
			return err
		}
		if dryRun {
			return app.printDryRun(http.MethodPost, "/api/review-queue/bulk", map[string]any{"action": "undo", "filters": f, "undoOf": args[0]})
		}
		if err := app.Confirm(fmt.Sprintf("Undo the decisions written by bulk request %s?", args[0])); err != nil {
			return err
		}
		a, _, err := app.API(cmd.Context())
		if err != nil {
			return err
		}
		n, err := a.BulkUndo(cmd.Context(), f, args[0])
		if err != nil {
			return err
		}
		return app.print(map[string]any{"request_id": args[0], "undone": n}, func(w io.Writer) {
			fmt.Fprintf(w, "Undid %d decision(s) from bulk request %s\n", n, args[0])
		})
	}
	return cmd
}

// describeFilter summarises a pair filter for the bulk confirmation.
func describeFilter(f api.PairFilter) string {
	var parts []string
	add := func(k, v string) {
		if v != "" {
			parts = append(parts, k+"="+oneLine(v))
		}
	}
	add("run", f.RunID)
	add("entity", f.EntityID)
	add("connector", f.ConnectorID)
	add("category", f.Category)
	add("status", f.ReviewStatus)
	add("search", f.Search)
	add("origin", f.Origin)
	add("domain", f.Domain)
	add("sample", f.Sample)
	if f.ConfidenceMin != nil {
		add("min-confidence", fmt.Sprint(*f.ConfidenceMin))
	}
	if f.ConfidenceMax != nil {
		add("max-confidence", fmt.Sprint(*f.ConfidenceMax))
	}
	if len(f.QueueItemIDs) > 0 {
		add("queue-items", fmt.Sprintf("%d ids", len(f.QueueItemIDs)))
	}
	return strings.Join(parts, " ")
}
