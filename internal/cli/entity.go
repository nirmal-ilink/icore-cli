package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
)

func newEntityCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "entity",
		Aliases: []string{"entities"},
		Short:   "Inspect master entities",
		Long:    "Master entities define what iCORE resolves (for example Customer 360): their attributes, sources and matching rules.",
		Example: `  icore entity list
  icore entity get 92237bcf-8fb9-5212-89f5-3badea5cd258`,
	}
	cmd.AddCommand(newEntityListCmd(app), newEntityGetCmd(app))
	return cmd
}

func newEntityListCmd(app *App) *cobra.Command {
	var activeOnly bool
	var lo listOpts
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List master entities",
		Example: "  icore entity list\n  icore entity list --active --domain healthcare -q",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			r, _, _, _ := app.Config()
			if err := lo.validate(); err != nil {
				return err
			}
			ents, err := a.Entities(cmd.Context(), activeOnly, r.Profile.Domains)
			if err != nil {
				return err
			}
			page, total := sliceList(ents, lo)
			return printList(app, page, total, func(e api.Entity) string { return e.ID },
				[]string{"ID", "NAME", "DOMAIN", "TEMPLATE", "ACTIVE", "ATTRIBUTES"},
				func(e api.Entity) []string {
					return []string{e.ID, e.Name, orDash(e.Domain), orDash(e.Template), fmt.Sprint(e.Active), fmt.Sprint(len(e.Attributes))}
				})
		},
	}
	cmd.Flags().BoolVar(&activeOnly, "active", false, "only active entities")
	lo.register(cmd, 100)
	return cmd
}

func newEntityGetCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "get <entity-id>",
		Short:   "Show a master entity and its attributes",
		Example: "  icore entity get 92237bcf-8fb9-5212-89f5-3badea5cd258\n  icore entity get 92237bcf-8fb9-5212-89f5-3badea5cd258 --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			if err := checkID("entity id", args[0]); err != nil {
				return err
			}
			e, err := a.Entity(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return app.print(e, func(w io.Writer) {
				app.table(w, []string{"FIELD", "VALUE"}, [][]string{
					{"id", e.ID}, {"name", e.Name}, {"description", orDash(e.Description)}, {"domain", orDash(e.Domain)},
					{"template", orDash(e.Template)}, {"active", fmt.Sprint(e.Active)}, {"owner", orDash(e.Owner)},
					{"created", shortTime(e.CreatedAt) + " by " + orDash(e.CreatedBy)}, {"updated", shortTime(e.UpdatedAt)},
					{"attributes", orDash(strings.Join(e.Attributes, ", "))},
				})
			})
		},
	}
}

func newGoldenCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "golden",
		Aliases: []string{"golden-record", "golden-records"},
		Short:   "Read golden records",
		Long:    "Golden records are the resolved, best-of-breed records iCORE builds for each master entity.",
		Example: `  icore golden list --entity 92237bcf-...
  icore golden get <record-id> --entity 92237bcf-...
  icore golden evidence <record-id> --entity 92237bcf-... --json`,
	}
	cmd.AddCommand(newGoldenListCmd(app), newGoldenGetCmd(app), newGoldenEvidenceCmd(app))
	return cmd
}

func newGoldenListCmd(app *App) *cobra.Command {
	var lo listOpts
	var entity string
	var retired bool
	cmd := &cobra.Command{
		Use:   "list --entity <entity-id>",
		Short: "List golden records of an entity",
		Long:  "List golden records of a master entity. National identifiers are masked by iCORE.",
		Example: `  icore golden list --entity 92237bcf-8fb9-5212-89f5-3badea5cd258
  icore golden list --entity 92237bcf-... --all -o jsonl > records.jsonl`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if entity == "" {
				return Usagef("--entity is required")
			}
			if err := checkID("entity id", entity); err != nil {
				return err
			}
			if err := lo.validate(); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			return runList(app, cmd.Context(), lo, 100, func(ctx context.Context, page, size int) (api.Page[api.GoldenRecord], error) {
				return a.GoldenRecordsPage(ctx, entity, retired, page, size)
			}, func(g api.GoldenRecord) string { return g.ID },
				[]string{"ID", "RECORD KEY", "STATUS", "REVIEW", "MEMBERS", "VERSION", "UPDATED"},
				func(g api.GoldenRecord) []string {
					return []string{g.ID, g.RecordKey, orDash(g.Status), orDash(g.ReviewStatus), fmtInt(g.MemberCount), fmtInt(g.Version), shortTime(g.UpdatedAt)}
				})
		},
	}
	lo.register(cmd, 25)
	cmd.Flags().StringVar(&entity, "entity", "", "master entity id (required)")
	cmd.Flags().BoolVar(&retired, "include-retired", false, "include retired records")
	return cmd
}

func newGoldenGetCmd(app *App) *cobra.Command {
	var entity string
	cmd := &cobra.Command{
		Use:     "get <record-id> --entity <entity-id>",
		Short:   "Show a golden record with its attributes and history",
		Example: "  icore golden get 76d6eafd-... --entity 92237bcf-...\n  icore golden get 76d6eafd-... --entity 92237bcf-... -o yaml",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if entity == "" {
				return Usagef("--entity is required")
			}
			if err := checkID("entity id", entity); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			g, err := a.GoldenRecord(cmd.Context(), entity, args[0])
			if err != nil {
				return err
			}
			return app.print(g, func(w io.Writer) {
				app.table(w, []string{"FIELD", "VALUE"}, [][]string{
					{"id", g.ID}, {"entity", g.EntityID}, {"master", orDash(g.MasterID)}, {"record key", orDash(g.RecordKey)},
					{"status", orDash(g.Status)}, {"review", orDash(g.ReviewStatus)}, {"version", fmtInt(g.Version)},
					{"members", fmtInt(g.MemberCount)}, {"origin", g.Origin}, {"updated", shortTime(g.UpdatedAt) + " by " + orDash(g.UpdatedBy)},
				})
				var attrs map[string]any
				if json.Unmarshal(g.Attributes, &attrs) == nil && len(attrs) > 0 {
					fmt.Fprintln(w)
					keys := make([]string, 0, len(attrs))
					for k := range attrs {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					rows := make([][]string, 0, len(keys))
					for _, k := range keys {
						rows = append(rows, []string{k, fmt.Sprint(attrValue(attrs[k]))})
					}
					app.table(w, []string{"ATTRIBUTE", "VALUE"}, rows)
				}
			})
		},
	}
	cmd.Flags().StringVar(&entity, "entity", "", "master entity id (required)")
	return cmd
}

// attrValue shows a scalar, or the "value" of an {value, source, ...} object.
func attrValue(v any) any {
	if m, ok := v.(map[string]any); ok {
		if x, ok := m["value"]; ok {
			return x
		}
	}
	if v == nil {
		return "-"
	}
	return v
}

func newGoldenEvidenceCmd(app *App) *cobra.Command {
	var entity string
	cmd := &cobra.Command{
		Use:   "evidence <record-id> --entity <entity-id>",
		Short: "Print a golden record's evidence pack",
		Long: `Print iCORE's evidence pack for a golden record: the record, its source
mappings, version history, governance actions and approval chain, as one JSON
document (for audits). Always JSON.`,
		Example: "  icore golden evidence 76d6eafd-... --entity 92237bcf-...\n  icore golden evidence 76d6eafd-... --entity 92237bcf-... > evidence.json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if entity == "" {
				return Usagef("--entity is required")
			}
			if err := checkID("entity id", entity); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			ev, err := a.GoldenEvidence(cmd.Context(), entity, args[0])
			if err != nil {
				return err
			}
			var v any
			if err := json.Unmarshal(ev, &v); err != nil {
				return err
			}
			if app.outputFormat() == "table" {
				enc := json.NewEncoder(app.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(v)
			}
			return app.print(v, nil)
		},
	}
	cmd.Flags().StringVar(&entity, "entity", "", "master entity id (required)")
	return cmd
}
